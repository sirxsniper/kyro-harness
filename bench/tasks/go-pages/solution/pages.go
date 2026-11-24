package pages

// Pages returns how many pages are needed to show total items with per
// items on each page. per must be at least 1, otherwise there are no pages.
func Pages(total, per int) int {
	if per <= 0 || total <= 0 {
		return 0
	}
	return (total + per - 1) / per
}
