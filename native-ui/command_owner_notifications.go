package nativeui

func (o *repositoryCommandOwner) setExecutor(execute commandExecution) {
	o.configMu.Lock()
	o.execute = execute
	o.configMu.Unlock()
}

func (o *repositoryCommandOwner) executor() commandExecution {
	o.configMu.RLock()
	defer o.configMu.RUnlock()
	return o.execute
}

func (o *repositoryCommandOwner) setDispatcher(dispatch commandDispatch) {
	o.configMu.Lock()
	o.dispatch = dispatch
	o.configMu.Unlock()
}

func (o *repositoryCommandOwner) dispatcher() commandDispatch {
	o.configMu.RLock()
	defer o.configMu.RUnlock()
	return o.dispatch
}

// enqueueNotificationLocked marks that owner state changed. The wake carries no
// result data, so multiple terminal events can share one pending notification.
func (o *repositoryCommandOwner) enqueueNotificationLocked(_ commandOutcome, closeQueue bool) {
	o.notifyMu.Lock()
	o.notifyPending = true
	if closeQueue {
		o.notifyClosed = true
	}
	o.notifyMu.Unlock()
}

func (o *repositoryCommandOwner) signalNotifications() {
	select {
	case o.notifyWake <- struct{}{}:
	default:
	}
}

// dispatchOutcomes is the only caller of the dispatcher. A blocked or
// reentrant UI dispatcher cannot block command acceptance, cancellation, or
// service execution. Current outcomes remain available in bounded owner slots
// independently of this coalesced wakeup.
func (o *repositoryCommandOwner) dispatchOutcomes() {
	for {
		o.notifyMu.Lock()
		if !o.notifyPending {
			closed := o.notifyClosed
			o.notifyMu.Unlock()
			if closed {
				return
			}
			<-o.notifyWake
			continue
		}
		o.notifyPending = false
		o.notifyMu.Unlock()

		callback := func() {
			defer func() { _ = recover() }()
			o.configMu.RLock()
			onOutcome := o.onOutcome
			o.configMu.RUnlock()
			if onOutcome != nil {
				onOutcome(commandOutcome{})
			}
		}
		func() {
			defer func() { _ = recover() }()
			o.configMu.RLock()
			dispatch := o.dispatch
			o.configMu.RUnlock()
			if dispatch == nil {
				callback()
				return
			}
			dispatch(callback)
		}()
	}
}
