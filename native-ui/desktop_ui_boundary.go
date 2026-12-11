package nativeui

// runOnUI is the outer, non-reentrant boundary for Desktop presentation state.
// Callbacks invoked while View is building a frame are already inside it and
// must call their direct method implementations rather than runOnUI again.
func (d *Desktop) runOnUI(update func()) {
	d.uiMu.Lock()
	defer func() {
		effects := d.takeUIEffectsOnUI()
		d.uiMu.Unlock()
		runUIEffects(effects)
	}()
	update()
}

// deferUIEffect queues work that may call external code or re-enter Desktop.
// Call it only while the UI boundary is held.
func (d *Desktop) deferUIEffect(effect func()) {
	if effect != nil {
		d.uiEffects = append(d.uiEffects, effect)
	}
}

func (d *Desktop) takeUIEffectsOnUI() []func() {
	effects := d.uiEffects
	d.uiEffects = nil
	return effects
}

func runUIEffects(effects []func()) {
	for _, effect := range effects {
		effect()
	}
}

// runOutsideUI releases the boundary for blocking work and cancellation. It
// reacquires the boundary before returning so callers can fence their commit.
// The caller must already own uiMu.
func (d *Desktop) runOutsideUI(work func()) {
	workDone := d.trackNoOwnerWork()
	if workDone == nil {
		return
	}
	effects := d.takeUIEffectsOnUI()
	d.uiMu.Unlock()
	defer func() {
		d.uiMu.Lock()
		workDone()
	}()
	runUIEffects(effects)
	work()
}

// trackNoOwnerWork admits work only before Close. Close changes closed under
// the same lock before starting Wait, so WaitGroup.Add cannot race Wait.
func (d *Desktop) trackNoOwnerWork() func() {
	d.stateMu.Lock()
	defer d.stateMu.Unlock()
	if d.closed {
		return nil
	}
	d.noOwnerWork.Add(1)
	d.noOwnerWorkPending++
	return func() {
		d.stateMu.Lock()
		d.noOwnerWorkPending--
		d.stateMu.Unlock()
		d.noOwnerWork.Done()
	}
}

func (d *Desktop) pendingBackgroundWork() bool {
	d.stateMu.Lock()
	defer d.stateMu.Unlock()
	return d.noOwnerWorkPending != 0
}
