//go:build db_integration

package crm

// HoldLargeTexts takes the turn of the large texts, as somebody's being read does, until release.
func HoldLargeTexts() (release func()) {
	largeTexts <- struct{}{}
	return func() { <-largeTexts }
}
