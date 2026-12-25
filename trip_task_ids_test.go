package mapsocket

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestTripTaskIDsOnCreateAndInTheResponse(t *testing.T) {
	var body map[string]any
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/trips" {
			t.Errorf("got %s %s", r.Method, r.URL.Path)
		}
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		_, _ = io.WriteString(w, `{"trip":{"id":"6f1c2a4e-0000-4000-8000-000000000001","externalId":"order-1041",
			"userId":"driver-118","status":"started","externalProjectId":"proj-17","externalTaskId":"task-204"},
			"events":[{"id":"e1","type":"user.started_trip","userId":"driver-118","createdAt":"2026-11-04T16:38:20.922Z",
			"trip":{"id":"6f1c2a4e-0000-4000-8000-000000000001","externalId":"order-1041","status":"started",
			"externalProjectId":"proj-17","externalTaskId":"task-204"}}]}`)
	})
	project, task := "proj-17", "task-204"
	res, err := c.Trips.Create(context.Background(), &TripCreateParams{ExternalID: "order-1041", UserID: "driver-118",
		ExternalProjectID: &project, ExternalTaskID: &task})
	if err != nil {
		t.Fatal(err)
	}
	if body["externalProjectId"] != "proj-17" || body["externalTaskId"] != "task-204" {
		t.Errorf("body = %v", body)
	}
	if res.Trip.ExternalProjectID == nil || *res.Trip.ExternalProjectID != "proj-17" ||
		res.Trip.ExternalTaskID == nil || *res.Trip.ExternalTaskID != "task-204" {
		t.Errorf("trip = %+v", res.Trip)
	}
	if len(res.Events) != 1 || res.Events[0].Trip == nil || res.Events[0].Trip.ExternalTaskID == nil ||
		*res.Events[0].Trip.ExternalTaskID != "task-204" {
		t.Errorf("events = %+v", res.Events)
	}
}

func TestTripWithoutTaskIDs(t *testing.T) {
	var raw string
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		raw = string(b)
		_, _ = io.WriteString(w, `{"trip":{"id":"t1","externalId":"o1","status":"started","externalProjectId":null,"externalTaskId":null},"events":[]}`)
	})
	res, err := c.Trips.Create(context.Background(), &TripCreateParams{ExternalID: "o1", UserID: "u1"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(raw, "externalProjectId") || strings.Contains(raw, "externalTaskId") {
		t.Errorf("unset ids were sent: %s", raw)
	}
	if res.Trip.ExternalProjectID != nil || res.Trip.ExternalTaskID != nil {
		t.Errorf("trip = %+v", res.Trip)
	}
}

func TestTripTaskTaken(t *testing.T) {
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		apiError(w, 409, "task_taken", `Project "proj-17" task "task-204" already has an active trip.`)
	})
	project, task := "proj-17", "task-204"
	_, err := c.Trips.Create(context.Background(), &TripCreateParams{ExternalID: "o2", UserID: "u2",
		ExternalProjectID: &project, ExternalTaskID: &task})
	var e *Error
	if !errors.As(err, &e) || e.Status != 409 || e.Code != CodeTaskTaken {
		t.Fatalf("err = %v", err)
	}
}

func TestTripAndEventTaskFilters(t *testing.T) {
	var got []string
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.URL.Path+"?"+r.URL.RawQuery)
		_, _ = io.WriteString(w, `{}`)
	})
	ctx := context.Background()
	if _, err := c.Trips.List(ctx, &TripListParams{ExternalProjectID: "proj-17", ExternalTaskID: "task-204"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Events.List(ctx, &EventListParams{TripID: "6f1c2a4e-0000-4000-8000-000000000001",
		ExternalProjectID: "proj 17", ExternalTaskID: "task-204"}); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"/v1/trips?externalProjectId=proj-17&externalTaskId=task-204",
		"/v1/events?externalProjectId=proj+17&externalTaskId=task-204&tripId=6f1c2a4e-0000-4000-8000-000000000001",
	}
	if len(got) != len(want) {
		t.Fatalf("got %d requests: %v", len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("request %d:\n got %s\nwant %s", i, got[i], want[i])
		}
	}
}
