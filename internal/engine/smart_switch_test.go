package engine

import "testing"

func TestEvaluateDomainProbeAndThreshold(t *testing.T) {
	probed := map[string]float64{
		"104.16.1.1": 20.0,
		"104.16.1.2": 16.0,
	}

	// Healthy multi-IP probe (avg = 18.0 MB/s >= SL 5.0)
	rc := evaluateDomainProbe([]string{"104.16.1.1", "104.16.1.2"}, probed, 2, 5.0)
	if !rc.healthy || rc.avgSpeed != 18.0 {
		t.Fatalf("expected healthy avg=18.0, got %+v", rc)
	}

	// New speed 20.5 MB/s is +13.9% over 18.0 MB/s (< 20% threshold) -> should NOT switch
	sw, _ := shouldSwitchByThreshold([]string{"172.67.1.1", "172.67.1.2"}, 20.5, rc.ips, rc.avgSpeed, 20.0)
	if sw {
		t.Fatal("expected +13.9% gain below 20% threshold not to switch")
	}

	// New speed 22.0 MB/s is +22.2% over 18.0 MB/s (>= 20% threshold) -> SHOULD switch
	sw, _ = shouldSwitchByThreshold([]string{"172.67.1.1", "172.67.1.2"}, 22.0, rc.ips, rc.avgSpeed, 20.0)
	if !sw {
		t.Fatal("expected +22.2% gain above 20% threshold to switch")
	}

	// Identical IP set even with +50% speed should skip redundant delete/create
	sw, _ = shouldSwitchByThreshold([]string{"104.16.1.2", "104.16.1.1"}, 30.0, rc.ips, rc.avgSpeed, 20.0)
	if sw {
		t.Fatal("identical IP set should skip DNS rewrite")
	}

	// Degraded active IP below SL -> unhealthy -> force switch
	degraded := evaluateDomainProbe([]string{"104.16.1.1", "104.16.9.9"}, probed, 2, 5.0)
	if degraded.healthy {
		t.Fatal("missing/unreachable active IP should mark domain probe unhealthy")
	}
	slow := evaluateDomainProbe([]string{"104.16.1.2"}, probed, 1, 18.0)
	if slow.healthy {
		t.Fatal("active IP below CFST_SL should mark domain probe unhealthy")
	}
}

func TestHistoryRoundTrip(t *testing.T) {
	dir := t.TempDir()
	h := loadAppliedHistory(dir)
	h.Domains["cdn.test.com"] = domainApplied{
		IPs:      []string{"104.16.1.1"},
		AvgSpeed: 25.4,
	}
	saveAppliedHistory(dir, h)

	loaded := loadAppliedHistory(dir)
	d, ok := loaded.Domains["cdn.test.com"]
	if !ok || len(d.IPs) != 1 || d.IPs[0] != "104.16.1.1" || d.AvgSpeed != 25.4 || loaded.UpdatedAt == 0 {
		t.Fatalf("unexpected loaded history: %+v", loaded)
	}
}
