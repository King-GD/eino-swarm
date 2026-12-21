package provider

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestDiscoveryRetriesOnlyWhileInterrupted(t *testing.T) {
	for _, tc := range []struct {
		name       string
		renewAt    int
		duringWait bool
		want       error
		reads      int
		elapsed    time.Duration
	}{
		{"recovered", 3, false, nil, 3, 15 * time.Second},
		{"still offline", 0, false, errCapabilityDiscoveryInterrupted, 3, 15 * time.Second},
		{"revoked on renewal", 2, false, ErrModelPolicy, 2, 5 * time.Second},
		{"revoked while waiting", 0, true, ErrModelPolicy, 1, 5 * time.Second},
		{"another caller restored", 0, true, nil, 1, 5 * time.Second},
		{"cancelled", 0, true, context.Canceled, 1, time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				reads := 0
				policyErr := errCapabilityDiscoveryInterrupted
				r := &recordingModel{
					gate: newBackoffGate(time.Second, time.Minute),
					policyUse: func() (func(), error) {
						if tc.duringWait && time.Since(start) >= time.Second {
							return func() {}, tc.want
						}
						return func() {}, policyErr
					},
					refreshPolicy: func(context.Context) error {
						reads++
						if reads == tc.renewAt {
							policyErr = tc.want
						}
						return nil
					},
				}
				if tc.want == context.Canceled {
					time.AfterFunc(time.Second, cancel)
				}
				_, finish, err := r.admit(ctx)
				if finish != nil {
					finish(nil)
				}
				if !errors.Is(err, tc.want) || reads != tc.reads || time.Since(start) != tc.elapsed {
					t.Fatalf("err=%v reads=%d elapsed=%v, want %v, %d, %v", err, reads, time.Since(start), tc.want, tc.reads, tc.elapsed)
				}
				if r.gate.probe || r.gate.failures != 0 {
					t.Fatal("discovery changed origin health")
				}
			})
		})
	}
}

func TestReconnectRenewsInterruptedDiscoveryAfterCooldown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var policyErr error
		reads := 0
		r := &recordingModel{
			gate:      newBackoffGate(time.Second, time.Minute),
			policyUse: func() (func(), error) { return func() {}, policyErr },
			refreshPolicy: func(context.Context) error {
				reads++
				if reads == 2 {
					policyErr = nil
				}
				return nil
			},
		}
		ctx, finish, err := r.admit(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		policyErr = errCapabilityDiscoveryInterrupted
		start := time.Now()
		err = ctx.Value(reconnectBackoffKey{}).(func() error)()
		finish(err)
		if err != nil || reads != 2 || time.Since(start) != 6*time.Second || r.gate.probe {
			t.Fatalf("reconnect err=%v reads=%d elapsed=%v probe=%v", err, reads, time.Since(start), r.gate.probe)
		}
	})
}
