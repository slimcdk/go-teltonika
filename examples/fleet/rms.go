// Package fleet is an example: how an application that exists already can take in the RMS client. RMS is one
// source among others there, behind a type of the application's own, with the application's words and errors.
// docs/integration.md goes through it step by step.
package fleet

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/slimcdk/go-teltonika/rms"
)

// Router is a router as this application thinks of one. The types of package rms stay in this file.
type Router struct {
	ID       int64
	Name     string
	Model    string
	Online   bool
	LastSeen time.Time // zero if it has never been connected
}

// ErrUnknownRouter spares the callers from knowing the errors of package rms.
var ErrUnknownRouter = errors.New("fleet: unknown router")

// RMS is the application's access to Teltonika's Remote Management System. One is enough: make it when the
// program starts, and share it.
type RMS struct {
	client *rms.Client
}

// NewRMS takes what the application has already: its settings and its logger. A test adds options of its own.
func NewRMS(token string, logger *slog.Logger, opts ...rms.Option) *RMS {
	opts = append([]rms.Option{rms.WithLogger(logger), rms.WithUserAgent("inventory/1.4")}, opts...)
	return &RMS{client: rms.New(token, opts...)}
}

// Routers returns every router that the token can see.
func (r *RMS) Routers(ctx context.Context) ([]Router, error) {
	var routers []Router
	for d, err := range r.client.Devices.ListAll(ctx, nil) {
		if err != nil {
			return nil, fmt.Errorf("list the routers in RMS: %w", err)
		}
		seen, _ := d.LastConnection()
		routers = append(routers, Router{ID: d.ID, Name: d.Name, Model: d.Model, Online: d.Online(), LastSeen: seen})
	}
	return routers, nil
}

// Restart asks RMS to restart a router, and returns the channel on which RMS tells how it goes.
func (r *RMS) Restart(ctx context.Context, id int64) (channel string, err error) {
	job, err := r.client.Devices.Reboot(ctx, []int64{id})
	if errors.Is(err, rms.ErrNotFound) {
		return "", ErrUnknownRouter
	}
	if err != nil {
		return "", fmt.Errorf("restart router %d: %w", id, err)
	}
	return job.Channel, nil
}

// Restarted waits until a restart has ended, and says whether it worked. It takes nothing but the router's ID and
// the channel, so another process can ask, for as long as RMS keeps the channel: 20 minutes.
func (r *RMS) Restarted(ctx context.Context, id int64, channel string) error {
	report, err := r.client.Job(channel).Wait(ctx, &rms.WaitOptions{Devices: []int64{id}})
	if err != nil {
		return fmt.Errorf("follow the restart of router %d: %w", id, err)
	}
	return report.Err()
}

// Reading is from before the application had the client: it decoded RMS's JSON by itself.
type Reading struct {
	ID          int64 `json:"id"`
	Signal      int64 `json:"signal"`
	Temperature int64 `json:"temperature"`
}

// Readings has kept its type and lets the client send the request.
func (r *RMS) Readings(ctx context.Context) ([]Reading, error) {
	var readings []Reading
	query := url.Values{"status": {"online"}, "limit": {"100"}}
	_, err := r.client.Do(ctx, http.MethodGet, "/devices", query, nil, &readings)
	return readings, err
}
