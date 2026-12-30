//go:build (!darwin || ios) && !windows

package osinput

import "errors"

func access() bool        { return false }
func requestAccess() bool { return false }

func mainDisplaySize() (float64, float64, error) {
	return 0, 0, errors.ErrUnsupported
}

func pointerPosition() (float64, float64, error) {
	return 0, 0, errors.ErrUnsupported
}

func move(x, y float64) error                                   { return errors.ErrUnsupported }
func click(x, y float64, btn Button, count int, mods Mod) error { return errors.ErrUnsupported }
func drag(fromX, fromY, toX, toY float64, steps int) error      { return errors.ErrUnsupported }
func scroll(x, y float64, dx, dy int, pixels bool) error        { return errors.ErrUnsupported }
func keyTap(key string, mods Mod) error                         { return errors.ErrUnsupported }
func typeText(text string) error                                { return errors.ErrUnsupported }
