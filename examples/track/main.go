// Command track sends one location, then lists the geofences near it.
//
//	MAPSOCKET_SECRET_KEY=sk_live_example go run ./examples/track
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"time"

	mapsocket "github.com/mapsocket/mapsocket-go"
)

func main() {
	client := mapsocket.NewClient(os.Getenv("MAPSOCKET_SECRET_KEY"))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// A circle geofence around a store. Upsert is safe to run again.
	_, _, err := client.Geofences.Upsert(ctx, "store", "lisbon-chiado", &mapsocket.GeofenceParams{
		Type:                  mapsocket.GeofenceCircle,
		Center:                mapsocket.NewPoint(38.7101, -9.1405),
		Radius:                mapsocket.Float64(150),
		Description:           mapsocket.String("Chiado store"),
		DwellThresholdMinutes: mapsocket.Int(10),
	})
	if err != nil {
		fail(err)
	}

	res, err := client.Track(ctx, &mapsocket.TrackParams{
		UserID:    "courier-118",
		Latitude:  38.7102,
		Longitude: -9.1404,
		Accuracy:  mapsocket.Float64(12),
		Stopped:   mapsocket.Bool(true),
	})
	if err != nil {
		fail(err)
	}
	for _, e := range res.Events {
		fmt.Printf("event %s for %s\n", e.Type, e.UserID)
	}

	near, err := client.Geofences.Search(ctx, &mapsocket.GeofenceSearchParams{Latitude: 38.7102, Longitude: -9.1404, Radius: 500})
	if err != nil {
		fail(err)
	}
	for _, g := range near {
		fmt.Printf("%s/%s %.0f m away\n", g.Tag, g.ExternalID, *g.Distance)
	}
}

func fail(err error) {
	var apiErr *mapsocket.Error
	if errors.As(err, &apiErr) {
		log.Fatalf("MapSocket API error %d %s: %s", apiErr.Status, apiErr.Code, apiErr.Message)
	}
	log.Fatal(err)
}
