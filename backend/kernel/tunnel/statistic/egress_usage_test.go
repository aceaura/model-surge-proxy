package statistic

import "testing"

func TestEgressUsageAggregationAndDrain(t *testing.T) {
	t.Cleanup(DrainEgressUsageForTest)
	DrainEgressUsageForTest()

	AddEgressTraffic("egr_a", 100, 200)
	AddEgressTraffic("egr_a", 50, 0)
	AddEgressTraffic("egr_b", 0, 7)
	AddEgressTraffic("", 999, 999)
	AddEgressTraffic("egr_a", 0, 0)
	AddEgressConnection("egr_a")
	AddEgressConnection("egr_a")
	AddEgressConnection("")

	drained := DrainEgressUsage()
	if len(drained) != 2 {
		t.Fatalf("expected 2 egress deltas, got %d: %#v", len(drained), drained)
	}
	a := drained["egr_a"]
	if a.Upload != 150 || a.Download != 200 || a.Connections != 2 {
		t.Fatalf("unexpected egr_a delta: %#v", a)
	}
	b := drained["egr_b"]
	if b.Upload != 0 || b.Download != 7 || b.Connections != 0 {
		t.Fatalf("unexpected egr_b delta: %#v", b)
	}
	if _, ok := drained[""]; ok {
		t.Fatal("empty inbound name must not be tracked")
	}

	if again := DrainEgressUsage(); len(again) != 0 {
		t.Fatalf("drain must reset counters, got %#v", again)
	}
}

func TestEgressUsageAccumulatesAfterDrain(t *testing.T) {
	t.Cleanup(DrainEgressUsageForTest)
	DrainEgressUsageForTest()

	AddEgressTraffic("egr_a", 10, 10)
	if drained := DrainEgressUsage(); len(drained) != 1 {
		t.Fatalf("expected one delta, got %#v", drained)
	}
	AddEgressTraffic("egr_a", 5, 6)
	AddEgressConnection("egr_a")
	drained := DrainEgressUsage()
	a := drained["egr_a"]
	if a.Upload != 5 || a.Download != 6 || a.Connections != 1 {
		t.Fatalf("counter must keep working after drain: %#v", a)
	}
}

func DrainEgressUsageForTest() { DrainEgressUsage() }
