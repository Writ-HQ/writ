package contacts

import "testing"

func TestIsLeap(t *testing.T) {
	for year, want := range map[int]bool{2024: true, 2026: false, 1900: false, 2000: true, 2100: false} {
		if isLeap(year) != want {
			t.Errorf("isLeap(%d) = %v", year, !want)
		}
	}
}
