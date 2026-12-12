package sysctl

import (
	"context"
	"errors"
	"fmt"
)

// Change is one requested write in an Apply batch.
type Change struct {
	Name  string `json:"name"`
	Value Value  `json:"value"`
	// Expected, when set, is the value the node must hold right before
	// the write. A mismatch stops the batch with ErrConflict.
	Expected *Value `json:"expected,omitempty"`
	// Action marks a write that is not an assignment, such as the
	// additive net.inet.carp.demotion: writing the old value back would
	// not undo it. Action changes are never rolled back and need
	// ApplyOptions.AllowNonReversible.
	Action bool `json:"action,omitempty"`
}

// ApplyOptions control Apply.
type ApplyOptions struct {
	// DryRun validates everything and reads current values, but writes
	// nothing.
	DryRun bool
	// Verify reads each value back after writing it; a different value
	// (the kernel may clamp or ignore a write) fails the change with
	// ErrConflict.
	Verify bool
	// RollbackOnError restores, in reverse order, the values this batch
	// wrote before a failure, but only where the node still holds the
	// value this batch wrote.
	RollbackOnError bool
	// AllowOpaqueWrite permits changes to opaque nodes.
	AllowOpaqueWrite bool
	// AllowNonReversible permits Action changes and writes to nodes the
	// library knows to be additive.
	AllowNonReversible bool
}

// Status is the outcome of one change.
type Status string

// Change outcomes.
const (
	StatusPlanned         Status = "planned"          // dry run: would be written
	StatusUnchanged       Status = "unchanged"        // already held the value; not written
	StatusApplied         Status = "applied"          // written (and verified, if asked)
	StatusSkipped         Status = "skipped"          // not attempted after an earlier failure
	StatusFailed          Status = "failed"           // the write failed; the old value is in place
	StatusIndeterminate   Status = "indeterminate"    // the write failed and the value is neither old nor new
	StatusRolledBack      Status = "rolled-back"      // written, then restored
	StatusRollbackFailed  Status = "rollback-failed"  // written; restoring failed
	StatusRollbackSkipped Status = "rollback-skipped" // written; not restored (changed since, or an action)
)

// ApplyItem reports one change.
type ApplyItem struct {
	Name   string `json:"name"`
	Status Status `json:"status"`
	Before *Value `json:"before,omitempty"`
	After  *Value `json:"after,omitempty"`
	Error  string `json:"error,omitempty"`
	Err    error  `json:"-"`
}

// ApplyResult reports a batch, one item per change in order.
type ApplyResult struct {
	Items []ApplyItem `json:"items"`
}

// Changed reports whether any value was left changed by the batch.
func (r ApplyResult) Changed() bool {
	for _, it := range r.Items {
		switch it.Status {
		case StatusApplied, StatusRollbackFailed, StatusRollbackSkipped, StatusIndeterminate:
			return true
		}
	}
	return false
}

// additive lists nodes whose writes add to the current value instead of
// replacing it. Generic rollback would double them.
var additive = map[string]bool{
	"net.inet.carp.demotion": true,
}

type prepared struct {
	ch     Change
	mib    []int32
	kind   Kind
	data   []byte
	want   Value
	before Value
	action bool
}

func setErr(it *ApplyItem, err error) {
	it.Err = err
	if err != nil {
		it.Error = err.Error()
	}
}

// Apply writes a batch of changes in order.
//
// Before any write, every change is validated: names resolve, nodes are
// writable, values encode for the node's kind, there are no duplicates,
// opaque and non-reversible writes are allowed, and Expected values
// match. If any check fails nothing is written and the result lists
// every change as skipped, with the reason on the failing one.
//
// Writes are not atomic. Right before each write the current value is
// compared with the value read during validation (or Expected); a node
// changed by someone else stops the batch with ErrConflict instead of
// being overwritten. A failed write is read back: if the node holds the
// new value the change counts as applied, if it holds the old value as
// failed, otherwise as indeterminate (ErrIndeterminate).
//
// The returned error is nil when every change was applied or unchanged.
// When the batch stopped after changing something it wraps
// ErrPartialApply as well as the cause.
func (c *Client) Apply(ctx context.Context, changes []Change, opts ApplyOptions) (ApplyResult, error) {
	res := ApplyResult{Items: make([]ApplyItem, len(changes))}
	for i, ch := range changes {
		res.Items[i] = ApplyItem{Name: ch.Name, Status: StatusSkipped}
	}
	if err := c.check(ctx); err != nil {
		return res, opErr("apply", "", nil, err)
	}

	c.writeM.Lock()
	defer c.writeM.Unlock()

	// Validate everything first.
	preps := make([]prepared, len(changes))
	seen := make(map[string]bool, len(changes))
	for i, ch := range changes {
		p, err := c.prepare(ch, seen, opts)
		if err != nil {
			err = opErr("apply", ch.Name, p.mib, err)
			setErr(&res.Items[i], err)
			return res, err
		}
		b := p.before
		res.Items[i].Before = &b
		preps[i] = p
	}

	if opts.DryRun {
		for i, p := range preps {
			if p.before.Equal(p.want) && !p.action {
				res.Items[i].Status = StatusUnchanged
			} else {
				res.Items[i].Status = StatusPlanned
			}
		}
		return res, nil
	}

	var failure error
	applied := []int{}
loop:
	for i, p := range preps {
		it := &res.Items[i]
		if err := ctx.Err(); err != nil {
			failure = opErr("apply", p.ch.Name, p.mib, err)
			break
		}
		cur, _, err := c.get(p.mib)
		if err != nil {
			failure = opErr("apply", p.ch.Name, p.mib, err)
			setErr(it, failure)
			it.Status = StatusFailed
			break
		}
		if !cur.Equal(p.before) {
			failure = opErr("apply", p.ch.Name, p.mib, fmt.Errorf("%w: value changed to %s since validation", ErrConflict, cur))
			setErr(it, failure)
			it.Status = StatusFailed
			break
		}
		if cur.Equal(p.want) && !p.action {
			it.Status = StatusUnchanged
			continue
		}

		werr := c.cfg.backend.Write(p.mib, p.data)
		after, _, rerr := c.get(p.mib)
		if rerr == nil {
			a := after
			it.After = &a
		}
		switch {
		case werr == nil:
			if opts.Verify && !p.action && (rerr != nil || !after.Equal(p.want)) {
				cause := rerr
				if cause == nil {
					cause = fmt.Errorf("%w: wrote %s, read back %s", ErrConflict, p.want, after)
				}
				failure = opErr("apply", p.ch.Name, p.mib, cause)
				setErr(it, failure)
				it.Status = StatusApplied // written; postcondition failed
				applied = append(applied, i)
				break loop
			}
			it.Status = StatusApplied
			applied = append(applied, i)
		case p.action:
			// An action's effect cannot be read back.
			failure = opErr("apply", p.ch.Name, p.mib, werr)
			setErr(it, failure)
			it.Status = StatusIndeterminate
			break loop
		case rerr == nil && after.Equal(p.want):
			it.Status = StatusApplied
			setErr(it, wrapErrno(werr))
			applied = append(applied, i)
		case rerr == nil && after.Equal(p.before):
			failure = opErr("apply", p.ch.Name, p.mib, werr)
			setErr(it, failure)
			it.Status = StatusFailed
			break loop
		default:
			failure = opErr("apply", p.ch.Name, p.mib, fmt.Errorf("%w: %w", ErrIndeterminate, wrapErrno(werr)))
			setErr(it, failure)
			it.Status = StatusIndeterminate
			break loop
		}
	}
	if failure == nil {
		return res, nil
	}
	if opts.RollbackOnError {
		for k := len(applied) - 1; k >= 0; k-- {
			i := applied[k]
			c.rollback(&res.Items[i], preps[i])
		}
	}
	if res.Changed() {
		return res, fmt.Errorf("%w: %w", ErrPartialApply, failure)
	}
	return res, failure
}

func (c *Client) prepare(ch Change, seen map[string]bool, opts ApplyOptions) (prepared, error) {
	p := prepared{ch: ch}
	if seen[ch.Name] {
		return p, fmt.Errorf("%w: duplicate change", ErrInvalid)
	}
	seen[ch.Name] = true
	mib, err := c.resolve(ch.Name)
	if err != nil {
		return p, err
	}
	p.mib = mib
	kind, flags, _, err := c.cfg.backend.Format(mib)
	if err != nil {
		return p, err
	}
	if !flags.Writable() {
		return p, ErrReadOnly
	}
	p.kind = kind
	p.action = ch.Action || additive[ch.Name]
	if p.action && !opts.AllowNonReversible {
		return p, fmt.Errorf("%w: %s is not reversible; set AllowNonReversible", ErrInvalid, ch.Name)
	}
	if kind == KindOpaque && !opts.AllowOpaqueWrite {
		return p, fmt.Errorf("%w: opaque write needs AllowOpaqueWrite", ErrInvalid)
	}
	p.data, err = encodeFor(kind, ch.Value, opts.AllowOpaqueWrite)
	if err != nil {
		return p, err
	}
	if p.want, err = decodeValue(kind, p.data); err != nil {
		return p, err
	}
	if kind == KindString {
		p.want.Raw = nil // kernel reads include the NUL; compare by Text
	}
	if p.before, _, err = c.get(mib); err != nil {
		return p, err
	}
	if ch.Expected != nil {
		exp := *ch.Expected
		if exp.Raw == nil || exp.Kind != kind {
			b, err := encodeFor(kind, exp, opts.AllowOpaqueWrite)
			if err != nil {
				return p, fmt.Errorf("expected value: %w", err)
			}
			if exp, err = decodeValue(kind, b); err != nil {
				return p, err
			}
		}
		if !p.before.Equal(exp) {
			return p, fmt.Errorf("%w: expected %s, found %s", ErrConflict, exp, p.before)
		}
	}
	return p, nil
}

func (c *Client) rollback(it *ApplyItem, p prepared) {
	if p.action {
		it.Status = StatusRollbackSkipped
		return
	}
	cur, _, err := c.get(p.mib)
	if err != nil {
		it.Status = StatusRollbackFailed
		setErr(it, errors.Join(it.Err, opErr("rollback", p.ch.Name, p.mib, err)))
		return
	}
	if !cur.Equal(p.want) && (it.After == nil || !cur.Equal(*it.After)) {
		// Someone changed it after us: do not clobber what is there now.
		it.Status = StatusRollbackSkipped
		return
	}
	data, err := encodeFor(p.kind, p.before, true)
	if err == nil {
		err = c.cfg.backend.Write(p.mib, data)
	}
	if err != nil {
		it.Status = StatusRollbackFailed
		setErr(it, errors.Join(it.Err, opErr("rollback", p.ch.Name, p.mib, err)))
		return
	}
	it.Status = StatusRolledBack
}
