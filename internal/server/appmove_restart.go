package server

import (
	"context"
	"fmt"
	"os"

	"homestead/internal/catalog"
	"homestead/internal/operation"
)

// stoppedMove tracks an app move between its stop step and the step that
// starts the stack again (S542). When a step in that window fails it
// restores the first-start files and starts the stack on its old
// settings, and the error says whether the app is running.
type stoppedMove struct {
	title, dir, project string
	stopped             bool
	// configWritten is set once the move began rewriting the stack's
	// configuration: the old settings may no longer be there, so the
	// stack is not started.
	configWritten bool
	backups       []seedBackup
}

type seedBackup struct {
	path    string
	data    []byte
	mode    os.FileMode
	existed bool
}

func backupSeed(path string) (seedBackup, error) {
	b := seedBackup{path: path}
	info, err := os.Stat(path)
	if os.IsNotExist(err) {
		return b, nil
	}
	if err != nil {
		return b, err
	}
	if b.data, err = os.ReadFile(path); err != nil {
		return b, err
	}
	b.existed, b.mode = true, info.Mode().Perm()
	return b, nil
}

func (b seedBackup) restore() error {
	if !b.existed {
		if err := os.Remove(b.path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	return os.WriteFile(b.path, b.data, b.mode)
}

// guard wraps a step in the stopped window: a failure goes through
// recover.
func (sm *stoppedMove) guard(step operation.StepDef, startsStack bool) operation.StepDef {
	run := step.Run
	name := step.Name
	step.Run = func(ctx context.Context) error {
		if name == "write-config" {
			sm.configWritten = true
		}
		err := run(ctx)
		if err == nil {
			if startsStack {
				sm.stopped = false
			}
			return nil
		}
		return sm.recover(ctx, name, err)
	}
	return step
}

// recover is the failure path: the first-start files go back as they
// were, the stack starts on its old settings, and the error says which
// state the app is in. Nothing is started against files that could not
// be put back.
func (sm *stoppedMove) recover(ctx context.Context, step string, cause error) error {
	if !sm.stopped {
		return cause
	}
	prefix := fmt.Sprintf("the move failed at %s: %v; ", step, cause)
	if sm.configWritten {
		return fmt.Errorf("%sthe app's settings were already changed, so %s was not started again and is stopped; fix the problem and approve the move again", prefix, sm.title)
	}
	for _, b := range sm.backups {
		if err := b.restore(); err != nil {
			return fmt.Errorf("%s%s is stopped: its old files could not be put back (%v), so it was not started", prefix, sm.title, err)
		}
	}
	if err := moveStart(ctx, sm.dir, sm.project); err != nil {
		return fmt.Errorf("%s%s is stopped and could not be started: %v", prefix, sm.title, err)
	}
	sm.stopped = false
	return fmt.Errorf("%s%s was started again on its old settings", prefix, sm.title)
}

// seedStep stops the stack and writes the seeds, remembering each file so
// a failure can put it back.
func (sm *stoppedMove) seedStep(seeds []catalog.MoveSeed) operation.StepDef {
	return operation.StepDef{Name: "seed-path", Run: func(ctx context.Context) error {
		if err := moveStop(ctx, sm.dir, sm.project); err != nil {
			// A failed stop may have stopped some containers: try to start
			// them.
			sm.stopped = true
			return sm.recover(ctx, "seed-path", err)
		}
		sm.stopped = true
		for _, seed := range seeds {
			b, err := backupSeed(seed.Source)
			if err != nil {
				return sm.recover(ctx, "seed-path", err)
			}
			sm.backups = append(sm.backups, b)
		}
		for _, seed := range seeds {
			if err := moveApplySeed(seed); err != nil {
				return sm.recover(ctx, "seed-path", err)
			}
		}
		return nil
	}}
}
