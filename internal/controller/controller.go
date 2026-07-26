package controller

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/armorking/sepia/internal/domain"
	"github.com/armorking/sepia/internal/workspace"
)

type Transition struct {
	TransitionID string          `json:"transition_id"`
	Sequence     int64           `json:"sequence"`
	From         domain.JobState `json:"from,omitempty"`
	To           domain.JobState `json:"to"`
	ResumeState  domain.JobState `json:"resume_state,omitempty"`
	Reason       string          `json:"reason,omitempty"`
	AtUTC        time.Time       `json:"at_utc"`
}

type Controller struct {
	mu              sync.Mutex
	layout          workspace.Layout
	lock            *workspace.Lock
	file            *os.File
	state           domain.JobState
	resumeState     domain.JobState
	sequence        int64
	cancelRequested bool
	closed          bool
}

var (
	openTransitionJournal = os.OpenFile
	openTransitionReader  = os.Open
	marshalTransition     = json.Marshal
	writeTransition       = func(f *os.File, data []byte) (int, error) { return f.Write(data) }
	syncTransition        = func(f *os.File) error { return f.Sync() }
	closeTransition       = func(f *os.File) error { return f.Close() }
	releaseLock           = func(lock *workspace.Lock) error { return lock.Release() }
)

// Open acquires the workspace lock and reconstructs state from transitions.jsonl.
func Open(layout workspace.Layout, staleAfter time.Duration) (*Controller, error) {
	lock, err := workspace.AcquireLock(layout.Lock, staleAfter)
	if err != nil {
		return nil, err
	}
	c := &Controller{layout: layout, lock: lock}
	if err := c.load(); err != nil {
		_ = lock.Release()
		return nil, err
	}
	f, err := openTransitionJournal(layout.Transitions, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		_ = lock.Release()
		return nil, fmt.Errorf("open transition journal: %w", err)
	}
	c.file = f
	if c.sequence == 0 {
		if err := c.appendLocked(domain.JobCreated, "controller initialized"); err != nil {
			_ = c.Close()
			return nil, err
		}
	}
	return c, nil
}

func (c *Controller) State() domain.JobState {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}

func (c *Controller) Transition(next domain.JobState, reason string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return errors.New("controller is closed")
	}
	if !validTransition(c.state, next, c.resumeState) {
		return fmt.Errorf("invalid job transition %s -> %s", c.state, next)
	}
	return c.appendLocked(next, reason)
}

// Pause records a durable pause at a caller-selected safe boundary.
func (c *Controller) Pause(reason string) error {
	return c.Transition(domain.JobPaused, reason)
}

func (c *Controller) Resume(reason string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return errors.New("controller is closed")
	}
	if c.state != domain.JobPaused || c.resumeState == "" {
		return errors.New("job is not resumable")
	}
	return c.appendLocked(c.resumeState, reason)
}

// Continue resumes either an explicitly paused job or a recoverable failure.
func (c *Controller) Continue(reason string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return errors.New("controller is closed")
	}
	if (c.state != domain.JobPaused && c.state != domain.JobCancelledSafe && c.state != domain.JobFailedRecoverable) || c.resumeState == "" {
		return errors.New("job is not resumable")
	}
	return c.appendLocked(c.resumeState, reason)
}

func Inspect(layout workspace.Layout) (domain.JobState, int64, error) {
	c := &Controller{layout: layout}
	if err := c.load(); err != nil {
		return "", 0, err
	}
	return c.state, c.sequence, nil
}

func (c *Controller) ResumeState() domain.JobState {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.resumeState
}

// RequestCancel is non-destructive. The terminal state is persisted by Checkpoint.
func (c *Controller) RequestCancel() {
	c.mu.Lock()
	c.cancelRequested = true
	c.mu.Unlock()
}

// Checkpoint commits a pending cancellation after the caller has flushed stage output.
func (c *Controller) Checkpoint(reason string) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.cancelRequested {
		return false, nil
	}
	if isTerminal(c.state) {
		return c.state == domain.JobCancelledSafe, nil
	}
	if err := c.appendLocked(domain.JobCancelledSafe, reason); err != nil {
		return false, err
	}
	c.cancelRequested = false
	return true, nil
}

func (c *Controller) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil
	}
	c.closed = true
	var result error
	if c.file != nil {
		if err := closeTransition(c.file); err != nil {
			result = fmt.Errorf("close transition journal: %w", err)
		}
	}
	if err := releaseLock(c.lock); err != nil && result == nil {
		result = err
	}
	return result
}

func (c *Controller) load() error {
	f, err := openTransitionReader(c.layout.Transitions)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("open transition journal for recovery: %w", err)
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	var previous domain.JobState
	var sequence int64
	for scanner.Scan() {
		var transition Transition
		if err := json.Unmarshal(scanner.Bytes(), &transition); err != nil {
			return fmt.Errorf("corrupt transition journal at sequence %d: %w", sequence+1, err)
		}
		if transition.Sequence != sequence+1 || transition.From != previous {
			return fmt.Errorf("non-contiguous transition journal at sequence %d", transition.Sequence)
		}
		if sequence == 0 {
			if transition.To != domain.JobCreated {
				return errors.New("transition journal must start in CREATED")
			}
		} else if !validTransition(previous, transition.To, transition.ResumeState) {
			return fmt.Errorf("invalid persisted transition %s -> %s", previous, transition.To)
		}
		sequence = transition.Sequence
		previous = transition.To
		c.resumeState = transition.ResumeState
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read transition journal: %w", err)
	}
	c.sequence = sequence
	c.state = previous
	return nil
}

func (c *Controller) appendLocked(next domain.JobState, reason string) error {
	now := time.Now().UTC()
	transition := Transition{
		Sequence: c.sequence + 1, From: c.state, To: next, Reason: reason, AtUTC: now,
	}
	if next == domain.JobPaused || next == domain.JobCancelledSafe || next == domain.JobFailedRecoverable {
		transition.ResumeState = c.state
	} else if c.state == domain.JobPaused || c.state == domain.JobCancelledSafe || c.state == domain.JobFailedRecoverable {
		transition.ResumeState = c.resumeState
	}
	transition.TransitionID = workspace.StableID(c.layout.Root, fmt.Sprint(transition.Sequence), string(transition.From), string(next))
	encoded, err := marshalTransition(transition)
	if err != nil {
		return fmt.Errorf("encode transition: %w", err)
	}
	encoded = append(encoded, '\n')
	if _, err := writeTransition(c.file, encoded); err != nil {
		return fmt.Errorf("append transition: %w", err)
	}
	if err := syncTransition(c.file); err != nil {
		return fmt.Errorf("sync transition: %w", err)
	}
	c.sequence = transition.Sequence
	c.state = next
	if next == domain.JobPaused || next == domain.JobCancelledSafe || next == domain.JobFailedRecoverable {
		c.resumeState = transition.ResumeState
	} else if transition.From == domain.JobPaused || transition.From == domain.JobCancelledSafe || transition.From == domain.JobFailedRecoverable {
		c.resumeState = ""
	}
	return nil
}

func validTransition(from, to, resume domain.JobState) bool {
	if from == "" {
		return to == domain.JobCreated
	}
	if isTerminal(from) {
		return false
	}
	if to == domain.JobCancelledSafe || to == domain.JobFailedRecoverable || to == domain.JobFailedFatal || to == domain.JobQuarantined {
		return true
	}
	if from == domain.JobFailedRecoverable || from == domain.JobCancelledSafe {
		return to == resume
	}
	if to == domain.JobPaused {
		return from != domain.JobCreated && from != domain.JobPaused
	}
	if from == domain.JobPaused {
		return to == resume
	}
	next := map[domain.JobState]domain.JobState{
		domain.JobCreated: domain.JobPreflight, domain.JobPreflight: domain.JobValidating,
		domain.JobValidating: domain.JobInventory, domain.JobInventory: domain.JobParsing,
		domain.JobParsing: domain.JobNormalizing, domain.JobNormalizing: domain.JobFiltering,
		domain.JobFiltering: domain.JobEncoding, domain.JobEncoding: domain.JobCorrelating,
		domain.JobCorrelating: domain.JobExporting, domain.JobExporting: domain.JobComplete,
	}
	return next[from] == to
}

func isTerminal(state domain.JobState) bool {
	switch state {
	case domain.JobComplete, domain.JobFailedFatal, domain.JobQuarantined:
		return true
	default:
		return false
	}
}
