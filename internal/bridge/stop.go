package bridge

import "sync"

// StopController coordinates a toggleable "stop gently after the current game"
// request between the UI and the bridge loop. A nil *StopController is safe to
// use and behaves as never-requested.
type StopController struct {
	mu        sync.Mutex
	requested bool
	notify    chan struct{}
}

// NewStopController returns a ready-to-use StopController.
func NewStopController() *StopController {
	return &StopController{
		notify: make(chan struct{}, 1),
	}
}

// Toggle flips the gentle-stop request and returns the new state.
func (s *StopController) Toggle() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	s.requested = !s.requested
	req := s.requested
	s.mu.Unlock()
	if req {
		select {
		case s.notify <- struct{}{}:
		default:
		}
	}
	return req
}

// Set sets the gentle-stop request state explicitly.
func (s *StopController) Set(v bool) {
	if s == nil {
		return
	}
	s.mu.Lock()
	prev := s.requested
	s.requested = v
	s.mu.Unlock()
	if v && !prev {
		select {
		case s.notify <- struct{}{}:
		default:
		}
	}
}

// Requested reports whether a gentle stop is currently scheduled.
func (s *StopController) Requested() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.requested
}

// Notify returns a channel signaled whenever a gentle stop is requested.
// Returns a nil channel when s is nil (which blocks forever in select).
func (s *StopController) Notify() <-chan struct{} {
	if s == nil {
		return nil
	}
	return s.notify
}
