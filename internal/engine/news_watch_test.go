package engine

import (
	"testing"
	"time"
)

func TestNewsDirection(t *testing.T) {
	for s, want := range map[string]int{
		"Damage Modifier reduced from 0.8 to 0.667.":                -1,
		"Cargo capacity reduced to 30 m3.":                          -1,
		"Mass reduced to 1,000,000 kg.":                             1,
		"Reduced the activation cost from 40 to 30.":                1,
		"Signature radius increased from 100 to 140":                -1,
		"has been increased to 5,000 units (from 3,500).":           1,
		"Drone bay is now 75 m3 (was 100)":                          -1,
		"10% bonus to rocket damage":                                0,
		"Explosion radius reduction bonus increased from 5% to 10%": 1,
		"The Praxis now has a different paint job":                  0,
	} {
		if got := NewsDirection(s); got != want {
			t.Errorf("%q: got %d, want %d", s, got, want)
		}
	}
}

func TestScanNews(t *testing.T) {
	day := func(s string) time.Time { d, _ := time.Parse("2006-01-02", s); return d }
	names := []NewsName{
		{1, "Praxis"}, {2, "Ultratidal Entropic Disintegrator I"}, {3, "Tritanium"},
		{4, "Unrefined Tritanium Formula"}, {5, "Moa"}, {6, "Hornet EC-300"}, {7, "Cargo"},
	}
	posts := []NewsPost{{ID: "p", Kind: "patch-notes", Title: "Patch Notes", Published: day("2026-11-10"), HTML: `
<h2>Patch Notes for 2026-12-17.1</h2>
<h3>Features &amp; Changes:</h3>
<ul><li>Balancing<ul>
  <li><strong>Praxis</strong><ul><li>Damage bonus increased from 5% to 7%.</li><li>Mass reduced to 1,000 kg.</li></ul></li>
  <li>Ultratidal Entropic Disintegrator I Damage Modifier reduced from 0.8 to 0.667.</li>
  <li>The following drones do more damage:<ul><li>Hornet EC-300</li></ul></li>
  <li>Cargo capacity reduced to 30 m3.</li>
</ul></li></ul>
<h3>Science &amp; Industry:</h3>
<ul><li>Reduced reaction time from 3600s to 360s.<ul><li>Unrefined Tritanium Formula</li></ul></li></ul>
<h3>Amarr - Dragoon Navy Issue</h3><p>10% bonus to drone hitpoints</p>
<h3>Defect Fixes:</h3><ul><li>Moa damage increased from 1 to 2.</li></ul>
<h2>Patch Notes for 2026-06-01.1</h2><h3>Changes</h3><ul><li>The Moa hull resistance increased from 1 to 2.</li></ul>`}}
	hits := ScanNews(posts, names, day("2026-11-01"), day("2026-12-26"))
	got := map[string]NewsHit{}
	for _, h := range hits {
		got[h.Name] = h
	}
	for name, want := range map[string]string{
		"Praxis":                              NewsStronger,
		"Ultratidal Entropic Disintegrator I": NewsWeaker,
		"Unrefined Tritanium Formula":         NewsSupply,
		"Dragoon Navy Issue":                  NewsNew,
		"Hornet EC-300":                       NewsStronger,
	} {
		if got[name].Effect != want {
			t.Errorf("%s: %+v, want %s", name, got[name], want)
		}
	}
	if len(got) != 5 {
		t.Errorf("fixes, old sections and ordinary words must not count: %+v", hits)
	}
	if h := got["Praxis"]; len(h.Quotes) != 2 || h.Upcoming || !h.Date.Equal(day("2026-12-17")) {
		t.Errorf("praxis: %+v", h)
	}
}

// A dev blog talks about what is coming, and may name nothing we know.
func TestScanNewsUpcoming(t *testing.T) {
	now := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	hits := ScanNews([]NewsPost{{ID: "d", Kind: "dev-blogs", Title: "Winter plans", Published: now.AddDate(0, 0, -2),
		HTML: `<p>We are introducing a new class of mining frigates next year.</p><p>Thanks for reading.</p>`}},
		nil, now.AddDate(0, 0, -30), now)
	if len(hits) != 1 || !hits[0].Upcoming || hits[0].Effect != NewsNew || hits[0].TypeID != 0 {
		t.Fatalf("got %+v", hits)
	}
}
