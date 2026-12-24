package relaysync

import "sync"

// editGate keeps a local edit (store write, then Enqueue stamping its clock)
// and a remote apply apart. Without it a remote change could land between
// the local write and its stamp: it passes the last-writer-wins check
// against the clock of the previous edit, overwrites the local write, and
// the emission that follows (the templates set is read back from the store)
// publishes that older value with the newest time, so every poste converges
// on a value older than both last writes.
//
// Local edits share the gate and may nest (an edit calling another edit
// never blocks on itself): a waiting apply does not stop new edits. A remote
// apply waits until no local edit is in flight and holds the gate alone.
type editGate struct {
	mu       sync.Mutex
	cond     *sync.Cond
	edits    int
	applying bool
}

func (gate *editGate) init() {
	if gate.cond == nil {
		gate.cond = sync.NewCond(&gate.mu)
	}
}

// beginEdit enters a local edit; the returned func ends it (idempotent).
func (gate *editGate) beginEdit() func() {
	gate.mu.Lock()
	gate.init()
	for gate.applying {
		gate.cond.Wait()
	}
	gate.edits++
	gate.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			gate.mu.Lock()
			gate.edits--
			if gate.edits == 0 {
				gate.cond.Broadcast()
			}
			gate.mu.Unlock()
		})
	}
}

// beginApply waits for the local edits in flight and holds the gate alone.
func (gate *editGate) beginApply() func() {
	gate.mu.Lock()
	gate.init()
	for gate.applying || gate.edits > 0 {
		gate.cond.Wait()
	}
	gate.applying = true
	gate.mu.Unlock()
	return func() {
		gate.mu.Lock()
		gate.applying = false
		gate.cond.Broadcast()
		gate.mu.Unlock()
	}
}

// BeginLocalEdit marks a local edit in flight: call it before writing the
// store and release it once the change is queued (Enqueue). Remote changes
// are not applied meanwhile, so the local write and its clock stay together.
func (engine *Engine) BeginLocalEdit() func() {
	if engine == nil {
		return func() {}
	}
	return engine.gate.beginEdit()
}
