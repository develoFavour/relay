// Package travel is the demo saga: it books a trip, waits for a durable
// timer and a human approval signal, charges, and compensates in reverse
// order when a late step fails.
package travel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/develoFavour/relay/internal/engine"
	"github.com/develoFavour/relay/sdk"
)

const (
	// WorkflowName is the registered workflow name.
	WorkflowName = "travel-booking"
	// WorkflowVersion is the registered workflow version.
	WorkflowVersion = 1

	ReserveFlight = "travel.reserve-flight"
	ReleaseFlight = "travel.release-flight"
	ReserveHotel  = "travel.reserve-hotel"
	ReleaseHotel  = "travel.release-hotel"
	ChargeCard    = "travel.charge-card"
	RefundCard    = "travel.refund-card"
	Confirm       = "travel.confirm"
)

// Request is the workflow input.
type Request struct {
	Traveler string `json:"traveler"`
	// FailConfirm forces the last step to fail so compensation is visible.
	FailConfirm bool `json:"failConfirm"`
}

// Reservation is a booked resource.
type Reservation struct {
	ID string `json:"id"`
}

// Charge is a captured payment.
type Charge struct {
	ID string `json:"id"`
}

// Approval is the human decision delivered as a signal.
type Approval struct {
	Approved bool `json:"approved"`
}

// Result is the workflow output.
type Result struct {
	Flight string `json:"flight"`
	Hotel  string `json:"hotel"`
	Charge string `json:"charge"`
}

// Workflow books a trip. Send the "approval" signal with
// {"approved": true} to continue past the review gate.
func Workflow(ctx *sdk.Context, input json.RawMessage) (result any, err error) {
	var req Request
	if len(input) > 0 {
		if err := json.Unmarshal(input, &req); err != nil {
			return nil, fmt.Errorf("decode input: %w", err)
		}
	}
	if req.Traveler == "" {
		req.Traveler = "anonymous"
	}

	saga := sdk.NewSaga(ctx)
	defer func() { err = saga.Compensate(err) }()

	var flight Reservation
	if err = ctx.Activity(ReserveFlight, req).Get(&flight); err != nil {
		return nil, err
	}
	saga.OnRollback(func() error { return ctx.Activity(ReleaseFlight, flight).Get(nil) })

	var hotel Reservation
	if err = ctx.Activity(ReserveHotel, req).Get(&hotel); err != nil {
		return nil, err
	}
	saga.OnRollback(func() error { return ctx.Activity(ReleaseHotel, hotel).Get(nil) })

	// Durable timer: give the customer a moment before the review gate.
	if err = ctx.Sleep(2 * time.Second); err != nil {
		return nil, err
	}

	var approval Approval
	if err = ctx.WaitForSignal("approval").Get(&approval); err != nil {
		return nil, err
	}
	if !approval.Approved {
		return nil, errors.New("booking rejected by approver")
	}

	var charge Charge
	if err = ctx.Activity(ChargeCard, req).Get(&charge); err != nil {
		return nil, err
	}
	saga.OnRollback(func() error { return ctx.Activity(RefundCard, charge).Get(nil) })

	if req.FailConfirm {
		return nil, errors.New("confirmation service unavailable")
	}
	if err = ctx.Activity(Confirm, req).Get(nil); err != nil {
		return nil, err
	}

	return Result{Flight: flight.ID, Hotel: hotel.ID, Charge: charge.ID}, nil
}

// --- activities ------------------------------------------------------------
//
// They are intentionally simple: the point of the demo is the orchestration
// in the event log, not the side effects themselves. Each derived ID uses the
// idempotency key, so a retry produces the same ID.

func reserveFlight(_ context.Context, in sdk.ActivityInput) (any, error) {
	return Reservation{ID: "FL-" + shortKey(in)}, nil
}

func reserveHotel(_ context.Context, in sdk.ActivityInput) (any, error) {
	return Reservation{ID: "HT-" + shortKey(in)}, nil
}

func chargeCard(_ context.Context, in sdk.ActivityInput) (any, error) {
	return Charge{ID: "CH-" + shortKey(in)}, nil
}

func releaseResource(_ context.Context, _ sdk.ActivityInput) (any, error) {
	return nil, nil
}

func shortKey(in sdk.ActivityInput) string {
	if len(in.IdempotencyKey) > 8 {
		return in.IdempotencyKey[:8]
	}
	return in.IdempotencyKey
}

// Register wires the demo into a registry.
func Register(reg *engine.Registry) error {
	if err := reg.RegisterWorkflow(WorkflowName, WorkflowVersion, Workflow); err != nil {
		return err
	}
	activities := map[string]sdk.ActivityFunc{
		ReserveFlight: reserveFlight,
		ReleaseFlight: releaseResource,
		ReserveHotel:  reserveHotel,
		ReleaseHotel:  releaseResource,
		ChargeCard:    chargeCard,
		RefundCard:    releaseResource,
		Confirm:       releaseResource,
	}
	for name, fn := range activities {
		if err := reg.RegisterActivity(name, fn); err != nil {
			return err
		}
	}
	return nil
}
