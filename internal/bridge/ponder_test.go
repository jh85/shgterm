package bridge

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jh85/shgterm/internal/config"
)

// writePonderFakeEngine writes a small executable fake USI engine script that
// records every command it receives to logPath and follows the scripted move
// responses.
func writePonderFakeEngine(t *testing.T, script string) (enginePath, cmdLogPath string) {
	t.Helper()
	dir := t.TempDir()
	cmdLogPath = filepath.Join(dir, "cmds.log")
	enginePath = filepath.Join(dir, "fake_ponder_usi.sh")
	body := "#!/bin/sh\nLOG=" + cmdLogPath + "\n" + script
	if err := os.WriteFile(enginePath, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return enginePath, cmdLogPath
}

type mockCSAServer struct {
	ln     net.Listener
	port   int
	wg     sync.WaitGroup
	errCh  chan error
	script func(r *bufio.Reader, w *bufio.Writer) error
}

func startMockCSAServer(t *testing.T, script func(r *bufio.Reader, w *bufio.Writer) error) *mockCSAServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &mockCSAServer{
		ln:     ln,
		port:   ln.Addr().(*net.TCPAddr).Port,
		errCh:  make(chan error, 1),
		script: script,
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		conn, err := ln.Accept()
		if err != nil {
			s.errCh <- err
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
		r := bufio.NewReader(conn)
		w := bufio.NewWriter(conn)
		s.errCh <- s.script(r, w)
	}()
	t.Cleanup(func() {
		_ = ln.Close()
		s.wg.Wait()
	})
	return s
}

func sendLines(w *bufio.Writer, lines ...string) error {
	for _, l := range lines {
		if _, err := w.WriteString(l + "\n"); err != nil {
			return err
		}
	}
	return w.Flush()
}

func startStandardGameSummary(r *bufio.Reader, w *bufio.Writer) error {
	line, err := r.ReadString('\n')
	if err != nil {
		return err
	}
	if !strings.HasPrefix(line, "LOGIN ") {
		return fmt.Errorf("expected LOGIN, got %q", line)
	}
	if err := sendLines(w,
		"LOGIN:tester OK",
		"BEGIN Game_Summary",
		"Protocol_Version:1.2",
		"Protocol_Mode:Server",
		"Format:Shogi 1.0",
		"Declaration:Jishogi 1.1",
		"Game_ID:test-ponder-1",
		"Name+:tester",
		"Name-:opponent",
		"Your_Turn:+",
		"Rematch_On_Draw:NO",
		"To_Move:+",
		"BEGIN Time",
		"Time_Unit:1sec",
		"Total_Time:300",
		"Byoyomi:0",
		"Increment:2",
		"Least_Time_Per_Move:0",
		"END Time",
		"BEGIN Position",
		"P1-KY-KE-GI-KI-OU-KI-GI-KE-KY",
		"P2 * -HI *  *  *  *  * -KA * ",
		"P3-FU-FU-FU-FU-FU-FU-FU-FU-FU",
		"P4 *  *  *  *  *  *  *  *  * ",
		"P5 *  *  *  *  *  *  *  *  * ",
		"P6 *  *  *  *  *  *  *  *  * ",
		"P7+FU+FU+FU+FU+FU+FU+FU+FU+FU",
		"P8 * +KA *  *  *  *  * +HI * ",
		"P9+KY+KE+GI+KI+OU+KI+GI+KE+KY",
		"+",
		"END Position",
		"END Game_Summary",
	); err != nil {
		return err
	}
	line, err = r.ReadString('\n')
	if err != nil {
		return err
	}
	if !strings.HasPrefix(line, "AGREE ") {
		return fmt.Errorf("expected AGREE, got %q", line)
	}
	return sendLines(w, "START:test-ponder-1")
}

func makePonderTestConfig(enginePath string, port int, ponder bool) *config.Config {
	return &config.Config{
		USI: config.USIEngine{
			Name: "FakePonder",
			Path: enginePath,
			Options: config.USIOptions{
				Order: []string{"USI_Ponder"},
				Map: map[string]config.USIOption{
					"USI_Ponder": {Type: "check", Value: ponder},
				},
			},
		},
		Server: config.Server{
			ProtocolVersion: config.ProtocolV121Floodgate,
			Host:            "127.0.0.1",
			Port:            port,
			ID:              "tester",
			Password:        "pw",
			TCPKeepalive:    config.TCPKeepalive{InitialDelay: 10},
		},
		Repeat:      1,
		AutoRelogin: false,
	}
}

func readCmdLog(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, ln := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if ln != "" {
			out = append(out, ln)
		}
	}
	return out
}

const ponderScript = `
move_num=0
pondering=0
while IFS= read -r line; do
  printf '%s\n' "$line" >> "$LOG"
  case "$line" in
    usi)
      echo "id name FakePonder"
      echo "id author test"
      echo "option name USI_Ponder type check default false"
      echo "usiok"
      ;;
    isready)
      echo "readyok"
      ;;
    "go ponder"*)
      pondering=1
      echo "info depth 10 score cp 55 nodes 1000 pv 2g2f 8c8d"
      ;;
    ponderhit)
      if [ "$pondering" = "1" ]; then
        pondering=0
        echo "info depth 12 score cp 60 nodes 2000 pv 2g2f 8c8d"
        echo "bestmove 2g2f ponder 8c8d"
      fi
      ;;
    stop)
      if [ "$pondering" = "1" ]; then
        pondering=0
        echo "bestmove 2g2f"
      fi
      ;;
    go*)
      move_num=$((move_num + 1))
      if [ "$move_num" = "1" ]; then
        echo "info depth 10 score cp 40 nodes 500 pv 7g7f 3c3d"
        echo "bestmove 7g7f ponder 3c3d"
      else
        echo "info depth 10 score cp 50 nodes 600 pv 2g2f 8c8d"
        echo "bestmove 2g2f"
      fi
      ;;
    quit)
      exit 0
      ;;
  esac
done
`

func TestBridgePonderHit(t *testing.T) {
	engPath, cmdLog := writePonderFakeEngine(t, ponderScript)
	srv := startMockCSAServer(t, func(r *bufio.Reader, w *bufio.Writer) error {
		if err := startStandardGameSummary(r, w); err != nil {
			return err
		}
		mv1, err := r.ReadString('\n')
		if err != nil {
			return err
		}
		if !strings.HasPrefix(mv1, "+7776FU") {
			return fmt.Errorf("expected +7776FU, got %q", mv1)
		}
		// Echo our move, wait briefly so shgterm starts pondering, then send predicted reply 3c3d.
		if err := sendLines(w, "+7776FU,T1"); err != nil {
			return err
		}
		time.Sleep(60 * time.Millisecond)
		if err := sendLines(w, "-3334FU,T1"); err != nil {
			return err
		}
		mv2, err := r.ReadString('\n')
		if err != nil {
			return err
		}
		if !strings.HasPrefix(mv2, "+2726FU") {
			return fmt.Errorf("expected +2726FU after ponderhit, got %q", mv2)
		}
		return sendLines(w, "+2726FU,T1", "%TORYO,T1", "#RESIGN", "#WIN")
	})

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := Run(ctx, Options{Config: makePonderTestConfig(engPath, srv.port, true)}); err != nil {
		t.Fatalf("bridge.Run: %v", err)
	}
	if err := <-srv.errCh; err != nil {
		t.Fatalf("server: %v", err)
	}

	cmds := readCmdLog(t, cmdLog)
	joined := strings.Join(cmds, "\n")
	if !strings.Contains(joined, "position startpos moves 7g7f 3c3d") {
		t.Fatalf("expected ponder position command, got:\n%s", joined)
	}
	if !strings.Contains(joined, "go ponder btime 303000 wtime 302000 binc 2000 winc 2000") {
		t.Fatalf("expected go ponder with incremented clock (300+2-1+2=303s), got:\n%s", joined)
	}
	if !strings.Contains(joined, "\nponderhit\n") {
		t.Fatalf("expected ponderhit on predicted reply 3c3d, got:\n%s", joined)
	}
}

func TestBridgePonderMiss(t *testing.T) {
	engPath, cmdLog := writePonderFakeEngine(t, ponderScript)
	srv := startMockCSAServer(t, func(r *bufio.Reader, w *bufio.Writer) error {
		if err := startStandardGameSummary(r, w); err != nil {
			return err
		}
		if _, err := r.ReadString('\n'); err != nil {
			return err
		}
		if err := sendLines(w, "+7776FU,T1"); err != nil {
			return err
		}
		time.Sleep(60 * time.Millisecond)
		// Send unpredicted reply 8c8d instead of 3c3d -> ponder miss!
		if err := sendLines(w, "-8384FU,T1"); err != nil {
			return err
		}
		mv2, err := r.ReadString('\n')
		if err != nil {
			return err
		}
		if !strings.HasPrefix(mv2, "+2726FU") {
			return fmt.Errorf("expected +2726FU after ponder miss, got %q", mv2)
		}
		return sendLines(w, "+2726FU,T1", "%TORYO,T1", "#RESIGN", "#WIN")
	})

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := Run(ctx, Options{Config: makePonderTestConfig(engPath, srv.port, true)}); err != nil {
		t.Fatalf("bridge.Run: %v", err)
	}
	if err := <-srv.errCh; err != nil {
		t.Fatalf("server: %v", err)
	}

	cmds := readCmdLog(t, cmdLog)
	joined := strings.Join(cmds, "\n")
	if strings.Contains(joined, "\nponderhit\n") {
		t.Fatalf("must NOT send ponderhit on ponder miss:\n%s", joined)
	}
	stopIdx := strings.Index(joined, "\nstop\n")
	pos2Idx := strings.Index(joined, "position startpos moves 7g7f 8c8d")
	if stopIdx < 0 || pos2Idx < 0 || stopIdx > pos2Idx {
		t.Fatalf("expected stop before new position on ponder miss:\n%s", joined)
	}
}

func TestBridgeGameEndDuringPonder(t *testing.T) {
	engPath, cmdLog := writePonderFakeEngine(t, ponderScript)
	srv := startMockCSAServer(t, func(r *bufio.Reader, w *bufio.Writer) error {
		if err := startStandardGameSummary(r, w); err != nil {
			return err
		}
		if _, err := r.ReadString('\n'); err != nil {
			return err
		}
		if err := sendLines(w, "+7776FU,T1"); err != nil {
			return err
		}
		time.Sleep(60 * time.Millisecond)
		// Opponent resigns while we are pondering!
		return sendLines(w, "%TORYO,T1", "#RESIGN", "#WIN")
	})

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := Run(ctx, Options{Config: makePonderTestConfig(engPath, srv.port, true)}); err != nil {
		t.Fatalf("bridge.Run: %v", err)
	}
	if err := <-srv.errCh; err != nil {
		t.Fatalf("server: %v", err)
	}

	cmds := readCmdLog(t, cmdLog)
	joined := strings.Join(cmds, "\n")
	stopIdx := strings.Index(joined, "\nstop\n")
	goIdx := strings.Index(joined, "\ngameover win")
	if stopIdx < 0 || goIdx < 0 || stopIdx > goIdx {
		t.Fatalf("expected stop (and drained bestmove) BEFORE gameover win:\n%s", joined)
	}
}

func TestBridgeNoPonderMove(t *testing.T) {
	noPonderScript := strings.ReplaceAll(ponderScript, "bestmove 7g7f ponder 3c3d", "bestmove 7g7f")
	engPath, cmdLog := writePonderFakeEngine(t, noPonderScript)
	srv := startMockCSAServer(t, func(r *bufio.Reader, w *bufio.Writer) error {
		if err := startStandardGameSummary(r, w); err != nil {
			return err
		}
		if _, err := r.ReadString('\n'); err != nil {
			return err
		}
		if err := sendLines(w, "+7776FU,T1", "-3334FU,T1"); err != nil {
			return err
		}
		mv2, err := r.ReadString('\n')
		if err != nil {
			return err
		}
		if !strings.HasPrefix(mv2, "+2726FU") {
			return fmt.Errorf("expected +2726FU, got %q", mv2)
		}
		return sendLines(w, "+2726FU,T1", "%TORYO,T1", "#RESIGN", "#WIN")
	})

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := Run(ctx, Options{Config: makePonderTestConfig(engPath, srv.port, true)}); err != nil {
		t.Fatalf("bridge.Run: %v", err)
	}
	if err := <-srv.errCh; err != nil {
		t.Fatalf("server: %v", err)
	}

	cmds := readCmdLog(t, cmdLog)
	joined := strings.Join(cmds, "\n")
	if strings.Contains(joined, "go ponder") {
		t.Fatalf("must NOT send go ponder when bestmove has no ponder move:\n%s", joined)
	}
}
