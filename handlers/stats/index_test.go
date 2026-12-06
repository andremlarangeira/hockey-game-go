package stats

import (
	"slices"
	"testing"
	"time"
)

func TestCompareAttendancePlayers(t *testing.T) {
	items := []AttendancePlayerView{
		{ID: 30, Name: "ana"},
		{ID: 20, Name: "Bento"},
		{ID: 10, Name: "Ana"},
		{ID: 50, Name: "Carlos"},
		{ID: 5, Name: "Carlos"},
	}

	slices.SortStableFunc(items, compareAttendancePlayers)

	wantIDs := []int64{10, 30, 20, 5, 50}
	wantNames := []string{"Ana", "ana", "Bento", "Carlos", "Carlos"}
	for i := range wantIDs {
		if items[i].ID != wantIDs[i] || items[i].Name != wantNames[i] {
			t.Fatalf("sorted[%d] = {ID:%d, Name:%q}, want {ID:%d, Name:%q}", i, items[i].ID, items[i].Name, wantIDs[i], wantNames[i])
		}
	}
}

func TestCompareMissing(t *testing.T) {
	t1 := time.Date(2026, 6, 1, 20, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 6, 5, 20, 0, 0, 0, time.UTC)

	items := []sortableAttendance{
		{view: AttendancePlayerView{ID: 1, Name: "Aarão"}, lastAt: &t2},
		{view: AttendancePlayerView{ID: 30, Name: "ana"}, lastAt: nil},
		{view: AttendancePlayerView{ID: 20, Name: "Bento"}, lastAt: nil},
		{view: AttendancePlayerView{ID: 10, Name: "Ana"}, lastAt: nil},
		{view: AttendancePlayerView{ID: 90, Name: "Diego"}, lastAt: &t1},
		{view: AttendancePlayerView{ID: 50, Name: "Carlos"}, lastAt: nil},
		{view: AttendancePlayerView{ID: 5, Name: "Carlos"}, lastAt: nil},
		{view: AttendancePlayerView{ID: 15, Name: "Diego"}, lastAt: &t1},
	}

	slices.SortStableFunc(items, compareMissing)

	wantIDs := []int64{10, 30, 20, 5, 50, 15, 90, 1}
	wantNames := []string{"Ana", "ana", "Bento", "Carlos", "Carlos", "Diego", "Diego", "Aarão"}
	for i := range wantIDs {
		if items[i].view.ID != wantIDs[i] || items[i].view.Name != wantNames[i] {
			t.Fatalf("sorted[%d] = {ID:%d, Name:%q}, want {ID:%d, Name:%q}", i, items[i].view.ID, items[i].view.Name, wantIDs[i], wantNames[i])
		}
	}
}
