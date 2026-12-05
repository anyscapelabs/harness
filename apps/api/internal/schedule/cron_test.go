package schedule

import (
	"testing"
	"time"
)

func TestNextDaily(t *testing.T) {
	loc, _ := time.LoadLocation("Africa/Johannesburg")
	after := time.Date(2026, 1, 1, 10, 30, 0, 0, loc)
	next, err := Next("0 9 * * *", after, loc)
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 1, 2, 9, 0, 0, 0, loc)
	if !next.Equal(want) {
		t.Fatalf("got %s want %s", next, want)
	}
}

func TestNextWeekday(t *testing.T) {
	loc, _ := time.LoadLocation("Africa/Johannesburg")
	after := time.Date(2026, 1, 1, 10, 30, 0, 0, loc)
	next, err := Next("0 9 * * 1", after, loc)
	if err != nil {
		t.Fatal(err)
	}
	if next.Weekday() != time.Monday {
		t.Fatalf("got %s", next)
	}
}

func TestNextEvery15(t *testing.T) {
	loc := time.UTC
	after := time.Date(2026, 1, 1, 10, 31, 0, 0, loc)
	next, err := Next("*/15 * * * *", after, loc)
	if err != nil {
		t.Fatal(err)
	}
	if next.Minute() != 45 {
		t.Fatalf("got %s", next)
	}
}

func TestInvalid(t *testing.T) {
	if _, err := Parse("bad"); err == nil {
		t.Fatal("expected error")
	}
	if _, err := Parse("60 * * * *"); err == nil {
		t.Fatal("expected out of range error")
	}
}
