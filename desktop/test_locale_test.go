package desktop

import "fmt"

// testTr resolves strings for tests without calling ui.Current outside a view.
func testTr(a *app, key string) string {
	if a.lang == 1 {
		return translate(localeEN, key)
	}
	return translate(localeZhHans, key)
}

func testTrf(a *app, key string, args ...any) string {
	return fmt.Sprintf(testTr(a, key), args...)
}
