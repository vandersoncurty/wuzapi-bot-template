package wuzapi

import (
	"encoding/json"
	"testing"
	"time"
)

func TestJSONTimeUnmarshal(t *testing.T) {
	// Number (unix seconds)
	var t1 JSONTime
	if err := json.Unmarshal([]byte(`1732767700`), &t1); err != nil {
		t.Fatalf("number: %v", err)
	}
	want := time.Unix(1732767700, 0)
	if time.Time(t1).Unix() != want.Unix() {
		t.Fatalf("got %v want %v", time.Time(t1), want)
	}

	// RFC3339 string
	var t2 JSONTime
	if err := json.Unmarshal([]byte(`"2024-11-28T13:41:43Z"`), &t2); err != nil {
		t.Fatalf("string: %v", err)
	}
	if time.Time(t2).Format(time.RFC3339) != "2024-11-28T13:41:43Z" {
		t.Fatalf("got %v", time.Time(t2))
	}

	// Empty should not error
	var t3 JSONTime
	if err := json.Unmarshal([]byte(`""`), &t3); err != nil {
		t.Fatalf("empty: %v", err)
	}
}
