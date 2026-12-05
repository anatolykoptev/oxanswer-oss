package main

// The icon vocabulary: the one place a state, role or kind maps to an icon and the words that
// stand for it. Every icon that replaces words carries those words as aria-label and title.
// upstream: go-panel (components.Icon with the same API; go-panel ships no icon set today).

// stateIcon maps a loop stage state (stDone, stWait, stRun, stUp) or a workflow node state
// (wsDone, wsWaiting, wsRunning, wsFailed, wsYou) to its icon and label.
func stateIcon(state string) (IconName, string) {
	switch state {
	case stDone: // = wsDone
		return IcCircleCheck, "done"
	case stRun, wsRunning:
		return IcLoaderCircle, "running"
	case stWait, wsYou:
		return IcHand, "your move"
	case wsFailed:
		return IcCircleX, "failed"
	case "skipped":
		return IcSkipForward, "skipped"
	}
	return IcCircle, "not yet"
}

// stateWord is the label of stateIcon: the words an icon-only state carries.
func stateWord(state string) string {
	_, w := stateIcon(state)
	return w
}

// iconSpins marks the one icon that animates (still under prefers-reduced-motion).
func iconSpins(n IconName) bool { return n == IcLoaderCircle }
