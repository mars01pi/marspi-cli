package runtime

type approval struct {
	id     uint64
	answer chan bool
}

func (session *Session) Confirm(message string, notify func(uint64, string)) bool {
	session.approvalMu.Lock()
	defer session.approvalMu.Unlock()

	session.mu.Lock()
	active := session.active
	if session.closed || active == nil || active.ctx.Err() != nil {
		session.mu.Unlock()
		return false
	}
	session.nextID++
	request := &approval{id: session.nextID, answer: make(chan bool, 1)}
	session.pending = request
	session.mu.Unlock()
	defer func() {
		session.mu.Lock()
		session.pending = nil
		session.mu.Unlock()
	}()

	notify(request.id, message)
	select {
	case allowed := <-request.answer:
		return allowed && active.ctx.Err() == nil
	case <-active.ctx.Done():
		return false
	}
}

func (session *Session) Approve(id uint64, allowed bool) bool {
	session.mu.Lock()
	defer session.mu.Unlock()
	if session.active == nil || session.pending == nil || session.pending.id != id || session.active.ctx.Err() != nil {
		return false
	}
	session.pending.answer <- allowed
	session.pending = nil
	return true
}
