package capacity

import (
	"sync"
	"testing"
	"time"
)

func TestTimeSeries_Add(t *testing.T) {
	ts := &TimeSeries{
		Name:       "test",
		MetricType: MetricLatency,
		MaxAge:     time.Minute,
	}

	ts.Add(1.0, nil)
	ts.Add(2.0, map[string]string{"host": "a"})
	ts.Add(3.0, nil)

	if len(ts.Points) != 3 {
		t.Fatalf("expected 3 points, got %d", len(ts.Points))
	}
	if ts.Points[0].Value != 1.0 {
		t.Errorf("expected first value 1.0, got %f", ts.Points[0].Value)
	}
	if ts.Points[1].Labels["host"] != "a" {
		t.Errorf("expected label host=a, got %v", ts.Points[1].Labels)
	}
}

func TestTimeSeries_Evict(t *testing.T) {
	ts := &TimeSeries{
		Name:       "evict-test",
		MetricType: MetricQueueDepth,
		MaxAge:     50 * time.Millisecond,
	}

	ts.Add(1.0, nil)
	ts.Add(2.0, nil)

	time.Sleep(60 * time.Millisecond)

	ts.Add(3.0, nil)

	if len(ts.Points) != 1 {
		t.Fatalf("expected 1 point after eviction, got %d", len(ts.Points))
	}
	if ts.Points[0].Value != 3.0 {
		t.Errorf("expected value 3.0, got %f", ts.Points[0].Value)
	}
}

func TestTimeSeries_EvictNoMaxAge(t *testing.T) {
	ts := &TimeSeries{
		Name:       "no-evict",
		MetricType: MetricThroughput,
	}

	ts.Add(1.0, nil)
	ts.Add(2.0, nil)
	ts.Add(3.0, nil)

	if len(ts.Points) != 3 {
		t.Fatalf("expected 3 points (no eviction), got %d", len(ts.Points))
	}
}

func TestTimeSeries_Average(t *testing.T) {
	ts := &TimeSeries{Name: "avg", MetricType: MetricLatency}

	if avg := ts.Average(); avg != 0 {
		t.Errorf("expected 0 for empty series, got %f", avg)
	}

	ts.Add(10.0, nil)
	ts.Add(20.0, nil)
	ts.Add(30.0, nil)

	if avg := ts.Average(); avg != 20.0 {
		t.Errorf("expected average 20.0, got %f", avg)
	}
}

func TestTimeSeries_Last(t *testing.T) {
	ts := &TimeSeries{Name: "last", MetricType: MetricLatency}

	if last := ts.Last(); last != 0 {
		t.Errorf("expected 0 for empty series, got %f", last)
	}

	ts.Add(5.0, nil)
	ts.Add(10.0, nil)

	if last := ts.Last(); last != 10.0 {
		t.Errorf("expected last 10.0, got %f", last)
	}
}

func TestTimeSeries_Trend(t *testing.T) {
	ts := &TimeSeries{Name: "trend", MetricType: MetricThroughput}

	if trend := ts.Trend(); trend != 0 {
		t.Errorf("expected 0 for empty series, got %f", trend)
	}

	ts.Points = []DataPoint{
		{Value: 1.0, Timestamp: time.Now()},
	}
	if trend := ts.Trend(); trend != 0 {
		t.Errorf("expected 0 for single-point series, got %f", trend)
	}

	ts.Points = []DataPoint{
		{Value: 1.0, Timestamp: time.Now()},
		{Value: 2.0, Timestamp: time.Now()},
		{Value: 3.0, Timestamp: time.Now()},
	}
	trend := ts.Trend()
	if trend <= 0 {
		t.Errorf("expected positive trend for increasing series, got %f", trend)
	}
}

func TestTimeSeries_ConcurrentAccess(t *testing.T) {
	ts := &TimeSeries{
		Name:       "concurrent",
		MetricType: MetricWorkerUtil,
		MaxAge:     time.Second,
	}

	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func(v float64) {
			defer wg.Done()
			ts.Add(v, nil)
		}(float64(i))
	}

	// Concurrent reads while writes happen
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ts.Average()
			ts.Last()
			ts.Trend()
		}()
	}

	wg.Wait()

	if len(ts.Points) == 0 {
		t.Fatal("expected points after concurrent writes")
	}
}
