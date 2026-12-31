package zhexrt

import (
	"testing"
	"time"
)

func checkSleepCancelled(t *testing.T, res Result[Unit], pos Pos) {
	t.Helper()
	if res.Err == nil {
		t.Fatal("cancelled sleep must fail")
	}
	err := res.Err
	if err.Pos != pos || err.Code != CodeCancelled || err.Operation != "duration.sleep" || err.Message != "duration.sleep was cancelled" {
		t.Fatalf("got pos=%+v code=%q operation=%q message=%q; want pos=%+v code=%q operation=%q message=%q",
			err.Pos, err.Code, err.Operation, err.Message, pos, CodeCancelled, "duration.sleep", "duration.sleep was cancelled")
	}
	if err.Details != nil {
		t.Fatalf("cancelled sleep details = %v, want none", err.Details)
	}
}

func TestDurationSleepZeroAndNegativeImmediate(t *testing.T) {
	pos := At("sleep.zhex", 2, 5)
	for _, tc := range []struct {
		name string
		d    Duration
	}{
		{"zero", 0},
		{"negative nanosecond", -1},
		{"negative millisecond", Duration(-1_000_000)},
		{"negative day", Duration(-24 * 60 * 60 * 1_000_000_000)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start := time.Now()
			res := DurationSleep(pos, tc.d, nil)
			if elapsed := time.Since(start); elapsed > 50*time.Millisecond {
				t.Fatalf("non-positive sleep blocked for %v", elapsed)
			}
			if res.Err != nil {
				t.Fatalf("non-positive sleep failed: %+v", res.Err)
			}
		})
	}
}

func TestDurationSleepPositiveElapsedBounds(t *testing.T) {
	pos := At("sleep.zhex", 3, 1)
	start := time.Now()
	res := DurationSleep(pos, Duration(25*time.Millisecond), nil)
	elapsed := time.Since(start)
	if res.Err != nil {
		t.Fatalf("positive sleep failed: %+v", res.Err)
	}
	if elapsed < 20*time.Millisecond {
		t.Fatalf("25 ms sleep returned after %v; the timer fired early", elapsed)
	}
	if elapsed > 5*time.Second {
		t.Fatalf("25 ms sleep returned after %v; the upper bound is 5 s", elapsed)
	}
}

func TestDurationSleepPendingCancellationConsumesBeforeReturn(t *testing.T) {
	pos := At("sleep.zhex", 4, 9)
	for _, tc := range []struct {
		name string
		d    Duration
	}{
		{"zero", 0},
		{"negative", -1},
		{"five seconds", Duration(5 * time.Second)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cancel := NewCancel()
			cancel.Signal()
			start := time.Now()
			res := DurationSleep(pos, tc.d, cancel)
			if elapsed := time.Since(start); elapsed > time.Second {
				t.Fatalf("pending-cancel sleep blocked for %v; it must return at once", elapsed)
			}
			checkSleepCancelled(t, res, pos)
			if cancel.Pending() {
				t.Fatal("pending flag must be consumed by the cancelled sleep")
			}
			select {
			case <-cancel.Wait():
				t.Fatal("consume must arm a fresh open wait channel")
			default:
			}
			// the next sleep succeeds: the cancellation was consumed
			if next := DurationSleep(pos, 0, cancel); next.Err != nil {
				t.Fatalf("sleep after a consumed cancellation failed: %+v", next.Err)
			}
			// and a fresh signal cancels again (re-armed)
			cancel.Signal()
			checkSleepCancelled(t, DurationSleep(pos, 0, cancel), pos)
			if cancel.Pending() {
				t.Fatal("second cancellation must be consumed too")
			}
		})
	}
}

func TestDurationSleepWakesOnCancelAndStopsTimer(t *testing.T) {
	pos := At("sleep.zhex", 7, 3)
	for turn := 0; turn < 3; turn++ {
		cancel := NewCancel()
		done := make(chan Result[Unit], 1)
		start := time.Now()
		go func() {
			time.Sleep(20 * time.Millisecond)
			cancel.Signal()
		}()
		go func() { done <- DurationSleep(pos, Duration(5*time.Second), cancel) }()
		select {
		case res := <-done:
			if elapsed := time.Since(start); elapsed > time.Second {
				t.Fatalf("turn %d: cancellation took %v to wake the sleep", turn, elapsed)
			}
			checkSleepCancelled(t, res, pos)
		case <-time.After(2 * time.Second):
			t.Fatalf("turn %d: sleep did not wake on cancellation", turn)
		}
		if cancel.Pending() {
			t.Fatalf("turn %d: pending flag must be consumed on wake", turn)
		}
		if elapsed := time.Since(start); elapsed > 2*time.Second {
			t.Fatalf("turn %d: the 5 s timer kept the sleep blocked for %v", turn, elapsed)
		}
	}
}

func TestDurationSleepNilCancelPlainSleep(t *testing.T) {
	pos := At("sleep.zhex", 9, 1)
	start := time.Now()
	res := DurationSleep(pos, Duration(25*time.Millisecond), nil)
	elapsed := time.Since(start)
	if res.Err != nil {
		t.Fatalf("plain sleep failed: %+v", res.Err)
	}
	if elapsed < 20*time.Millisecond || elapsed > 5*time.Second {
		t.Fatalf("plain 25 ms sleep took %v", elapsed)
	}
	// a fresh cancel with no signal also sleeps to completion
	cancel := NewCancel()
	start = time.Now()
	if res := DurationSleep(pos, Duration(20*time.Millisecond), cancel); res.Err != nil {
		t.Fatalf("unsignalled sleep failed: %+v", res.Err)
	}
	if elapsed := time.Since(start); elapsed < 15*time.Millisecond {
		t.Fatalf("unsignalled 20 ms sleep returned after %v", elapsed)
	}
}

func TestDurationSleepActiveUsesTheInstalledCancel(t *testing.T) {
	pos := At("sleep.zhex", 1, 1)
	old := activeCancel
	t.Cleanup(func() { activeCancel = old })

	cancel := NewCancel()
	activeCancel = cancel
	cancel.Signal()
	checkSleepCancelled(t, DurationSleepActive(pos, 0), pos)
	if cancel.Pending() {
		t.Fatal("the active cancellation must be consumed")
	}
	if res := DurationSleepActive(pos, 0); res.Err != nil {
		t.Fatalf("sleep after consuming the active cancellation failed: %+v", res.Err)
	}

	// without an installed cancellation the active form sleeps plainly
	activeCancel = nil
	if res := DurationSleepActive(pos, Duration(15*time.Millisecond)); res.Err != nil {
		t.Fatalf("active sleep without a cancel failed: %+v", res.Err)
	}
}

func TestDurationSleepTimerExpiryLeavesLateSignalPending(t *testing.T) {
	pos := At("sleep.zhex", 2, 1)
	cancel := NewCancel()
	// The timer wins: a signal arriving after expiry stays pending for the
	// next interruptible call instead of being consumed by this one.
	if res := DurationSleep(pos, Duration(15*time.Millisecond), cancel); res.Err != nil {
		t.Fatalf("short sleep failed: %+v", res.Err)
	}
	cancel.Signal()
	if !cancel.Pending() {
		t.Fatal("a signal after expiry must stay pending")
	}
	// the next sleep consumes it, even for a non-positive duration
	checkSleepCancelled(t, DurationSleep(pos, 0, cancel), pos)
}

func TestDurationSleepRearmsAfterRacedConsume(t *testing.T) {
	pos := At("sleep.zhex", 3, 1)
	cancel := NewCancel()
	start := time.Now()
	done := make(chan Result[Unit], 1)
	go func() {
		done <- DurationSleep(pos, Duration(80*time.Millisecond), cancel)
	}()
	time.Sleep(15 * time.Millisecond)
	// Signal and immediately consume; if DurationSleep lost the consume race
	// it must keep sleeping rather than returning early.
	cancel.Signal()
	consumedHere := cancel.Consume()
	res := <-done
	elapsed := time.Since(start)
	if consumedHere {
		if res.Err != nil {
			t.Fatalf("expected Ok after cancel was consumed elsewhere, got %+v", res.Err)
		}
		if elapsed < 65*time.Millisecond {
			t.Fatalf("sleep returned early after %v (want ~80ms)", elapsed)
		}
	}
}
