package service

import (
	"testing"
	"time"

	"flower-order-api/internal/model"
)

func TestValidateShift(t *testing.T) {
	cases := []struct {
		in   ShiftInput
		good bool
	}{
		{ShiftInput{Name: "day", StartTime: "09:00", EndTime: "18:00"}, true},
		{ShiftInput{Name: "night", StartTime: "22:00", EndTime: "06:00", CrossDay: true}, true},
		{ShiftInput{Name: "", StartTime: "09:00", EndTime: "18:00"}, false},
		{ShiftInput{Name: "bad", StartTime: "18:00", EndTime: "09:00"}, false},
		{ShiftInput{Name: "bad cross", StartTime: "09:00", EndTime: "18:00", CrossDay: true}, false},
	}
	for _, c := range cases {
		if got := validateShift(c.in); (got == nil) != c.good {
			t.Errorf("validateShift(%+v)=%v, good=%v", c.in, got, c.good)
		}
	}
}

func TestScheduleTimesCrossDay(t *testing.T) {
	old := time.Local
	time.Local = time.UTC
	defer func() { time.Local = old }()
	day, start, end, err := scheduleTimes("2026-08-17", &model.Shift{StartTime: "22:00", EndTime: "06:00", CrossDay: true})
	if err != nil {
		t.Fatal(err)
	}
	if day.Format("2006-01-02") != "2026-08-17" || start.Format(time.RFC3339) != "2026-08-17T22:00:00Z" || end.Format(time.RFC3339) != "2026-08-18T06:00:00Z" {
		t.Fatalf("unexpected range: day=%v start=%v end=%v", day, start, end)
	}
}
