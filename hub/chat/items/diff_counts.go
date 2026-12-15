package items

// Counts 统计补丁增删行和总行数。未载入正文时使用核心返回的计数。
func (d *Diff) Counts() (added, removed, total int) {
	if d == nil {
		return 0, 0, 0
	}
	if len(d.Hunks) == 0 && (d.Deferred || d.Added > 0 || d.Removed > 0 || d.LineCount > 0) {
		return d.Added, d.Removed, d.LineCount
	}
	for _, h := range d.Hunks {
		for _, l := range h.Lines {
			switch l.Kind {
			case Added:
				added++
			case Removed:
				removed++
			}
		}
		total += len(h.Lines)
	}
	return added, removed, total
}
