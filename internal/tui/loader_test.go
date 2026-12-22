package tui

import "testing"

func TestLoaderStyleNormalization(t *testing.T) {
	cases := map[string]loaderStyle{
		"":        loaderSpinner,
		"nope":    loaderSpinner,
		"SPINNER": loaderSpinner,
		"shimmer": loaderShimmer,
		"WAVE":    loaderWave,
	}
	for value, want := range cases {
		if got := normalizeLoaderStyle(value); got != want {
			t.Errorf("normalizeLoaderStyle(%q) = %q, want %q", value, got, want)
		}
	}
}

func TestApplyLoaderSavesAndApplies(t *testing.T) {
	m := newPanelModel()
	var saved loaderStyle
	m.saveLoader = func(v loaderStyle) error { saved = v; return nil }
	m.customize.open()

	m.applyLoader(customizeRow{section: sectionLoader, loader: loaderShimmer, label: "Shimmer"})

	if saved != loaderShimmer || m.loader != loaderShimmer {
		t.Fatalf("loader not applied: saved=%q live=%q", saved, m.loader)
	}
	if m.customize.active {
		t.Fatal("customize panel stayed open after choosing a loader")
	}
}

func TestLoaderGroupOffersEveryStyle(t *testing.T) {
	rows := customizeChoices(sectionLoader)
	if len(rows) != len(loaderChoices) {
		t.Fatalf("loader rows = %d, want %d", len(rows), len(loaderChoices))
	}
	for _, row := range rows {
		if row.section != sectionLoader || row.loader == "" {
			t.Errorf("bad loader row: %+v", row)
		}
	}
}
