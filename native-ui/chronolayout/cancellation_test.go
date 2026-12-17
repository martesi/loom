package chronolayout

import (
	"context"
	"errors"
	"testing"
)

type cancelDuringPivot struct {
	context.Context
	cancel context.CancelFunc
	polls  int
}

func (c *cancelDuringPivot) Err() error {
	c.polls++
	if c.polls == 2 {
		c.cancel()
	}
	return c.Context.Err()
}

func TestTableauStopsDuringDensePivot(t *testing.T) {
	// A cancellation check must occur inside one dense pivot, not merely
	// after an expensive solve returns.
	a := make([][]float64, 32)
	for i := range a {
		a[i] = make([]float64, 32)
		for j := range a[i] {
			a[i][j] = float64(i + j + 1)
		}
	}
	table := newSimplex(context.Background(), a, make([]float64, 32), make([]float64, 32))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	table.ctx = &cancelDuringPivot{Context: ctx, cancel: cancel}
	if err := table.pivot(0, 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("dense pivot continued after cancellation: %v", err)
	}
}

func TestCanceledLayoutDoesNotReturnGeometry(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	got, err := LayoutChronologicalGraphContext(ctx, Input{Nodes: []Node{{ID: "a", Width: 100, Height: 80}}})
	if !errors.Is(err, context.Canceled) || got.Components != nil || got.Staged != nil {
		t.Fatalf("canceled layout published geometry: %#v / %v", got, err)
	}
}
