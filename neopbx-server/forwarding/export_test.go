package forwarding

// SetTestHooks sets the store's test hooks: afterTickRead runs after Tick
// read the ended statuses, beforeCodeWrite before a dial code's status is
// written.
func (s *Store) SetTestHooks(afterTickRead, beforeCodeWrite func()) {
	s.afterTickRead, s.beforeCodeWrite = afterTickRead, beforeCodeWrite
}
