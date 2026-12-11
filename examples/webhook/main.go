// Command webhook receives MapSocket webhooks and verifies their signatures.
//
//	MAPSOCKET_WEBHOOK_SECRET=whsec_example go run ./examples/webhook
package main

import (
	"errors"
	"io"
	"log"
	"net/http"
	"os"

	mapsocket "github.com/mapsocket/mapsocket-go"
	"github.com/mapsocket/mapsocket-go/webhook"
)

func main() {
	secret := os.Getenv("MAPSOCKET_WEBHOOK_SECRET")

	http.HandleFunc("POST /webhooks/mapsocket", func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			http.Error(w, "can't read body", http.StatusBadRequest)
			return
		}
		ev, err := webhook.Verify(body, r.Header.Get(webhook.SignatureHeader), secret, 0)
		if err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, webhook.ErrInvalidSignature) || errors.Is(err, webhook.ErrExpired) {
				status = http.StatusUnauthorized
			}
			http.Error(w, "invalid webhook", status)
			return
		}

		switch ev.Type {
		case mapsocket.EventUserEnteredGeofence, mapsocket.EventUserExitedGeofence:
			log.Printf("%s %s %s/%s", ev.Event.UserID, ev.Type, ev.Event.Geofence.Tag, ev.Event.Geofence.ExternalID)
		case mapsocket.EventUserArrivedAtTripDestination:
			if ev.Event.Trip != nil {
				log.Printf("%s arrived (trip %s)", ev.Event.UserID, ev.Event.Trip.ExternalID)
			}
		default:
			log.Printf("event %s", ev.Type)
		}
		w.WriteHeader(http.StatusNoContent)
	})

	log.Println("listening on :8080")
	log.Fatal(http.ListenAndServe(":8080", nil))
}
