package cmd

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Apothic-AI/subrouterctl/internal/render"
	"github.com/Apothic-AI/subrouterctl/pkg/api"
)

// The catalogue tables gained a TPS column when the API started returning a
// platform-measured output speed per model offer. These tests pin the column
// layout and the two cases that matter: a measured offer prints its speed, and
// an offer the platform has not measured prints a dash rather than 0.0.

func TestModelColumnsMatchEveryRowWidth(t *testing.T) {
	models := []api.MarketplaceModel{
		{ModelName: "demo-chat", ProviderName: "Demo", Category: "chat", InputPrice: 0.15,
			OutputPrice: 0.6, PriceCurrency: "USD", Availability: 99.5, Rating: 4.5,
			ContextLength: 128000, OutputTokensPerSecond: 124.5, OutputSpeedSamples: 42},
		{ModelName: "unmeasured", ProviderName: "Demo"},
	}
	cols := modelColumns()
	for i, row := range modelRows(models) {
		if len(row) != len(cols) {
			t.Fatalf("row %d has %d cells, the table has %d columns", i, len(row), len(cols))
		}
	}
}

func TestModelRowsRenderOutputSpeed(t *testing.T) {
	// This is the table half of the unmeasured-offer contract: the table shows a
	// dash, while -o json shows 0 with 0 samples (pinned by
	// TestUnmeasuredOfferJSONShape in pkg/api). Both describe the same state.
	cols := modelColumns()
	tpsIndex := -1
	for i, c := range cols {
		if c.Title == "TPS" {
			tpsIndex = i
		}
	}
	if tpsIndex < 0 {
		t.Fatalf("the catalogue table has no TPS column: %v", cols)
	}

	rows := modelRows([]api.MarketplaceModel{
		{ModelName: "measured", OutputTokensPerSecond: 124.53, OutputSpeedSamples: 42},
		{ModelName: "unmeasured"},
	})
	if got, want := rows[0][tpsIndex], "124.5"; got != want {
		t.Errorf("measured offer renders TPS %q, want %q", got, want)
	}
	if got, want := rows[1][tpsIndex], "-"; got != want {
		t.Errorf("unmeasured offer renders TPS %q, want %q", got, want)
	}
}

func TestTPSCell(t *testing.T) {
	cases := []struct {
		tps     float64
		samples int
		want    string
	}{
		{0, 0, "-"},
		{124.53, 42, "124.5"},
		{0, 7, "0.0/7"},
	}
	for _, c := range cases {
		if got := tpsCell(c.tps, c.samples); got != c.want {
			t.Errorf("tpsCell(%v, %d) = %q, want %q", c.tps, c.samples, got, c.want)
		}
	}
}

func TestTPSDetail(t *testing.T) {
	if got, want := tpsDetail(124.5, 42), "124.5 tok/s from 42 samples"; got != want {
		t.Errorf("tpsDetail = %q, want %q", got, want)
	}
	if got, want := tpsDetail(0, 0), "not measured"; got != want {
		t.Errorf("tpsDetail = %q, want %q", got, want)
	}
}

func TestProviderColumnsMatchEveryRowWidth(t *testing.T) {
	providers := []api.MarketplaceProvider{
		{Slug: "demo", CompanyName: "Demo", Status: "1", Availability: 99.5, Rating: 4.5,
			ModelCount: 10, CreditScore: 500, RiskModelCount: 2, ReportAnomalyCount: 1,
			GuaranteeLevel: "4"},
	}
	cols := providerColumns()
	for i, row := range providerRows(providers) {
		if len(row) != len(cols) {
			t.Fatalf("row %d has %d cells, the table has %d columns", i, len(row), len(cols))
		}
	}
}

func TestProviderRowsRenderRiskAndReports(t *testing.T) {
	cols := providerColumns()
	index := func(title string) int {
		for i, c := range cols {
			if c.Title == title {
				return i
			}
		}
		t.Fatalf("the provider table has no %s column: %v", title, cols)
		return -1
	}
	rows := providerRows([]api.MarketplaceProvider{{
		Slug: "demo", CompanyName: "Demo Provider", Status: "1", Availability: 99.5,
		Rating: 4.5, ModelCount: 10, CreditScore: 512, RiskModelCount: 3,
		ReportAnomalyCount: 2, GuaranteeLevel: "4",
	}})
	if got, want := rows[0][index("RISK")], "3"; got != want {
		t.Errorf("RISK cell = %q, want %q", got, want)
	}
	if got, want := rows[0][index("REPORTS")], "2"; got != want {
		t.Errorf("REPORTS cell = %q, want %q", got, want)
	}
}

func TestCreditInputsExplainsTheScore(t *testing.T) {
	got := creditInputs(api.MarketplaceProvider{
		CreditBaseSpendUSD:     250,
		CreditPaidUserCount:    7,
		CreditReviewAdjustment: 1.5,
		CreditReviewCount:      2,
		CreditReportAdjustment: -0.5,
		CreditReportCount:      1,
		CreditSocialMultiplier: 1.2,
	})
	want := "base $250.00, paid users 7, review +1.50 (n=2), report -0.50 (n=1), social x1.20"
	if got != want {
		t.Errorf("creditInputs = %q, want %q", got, want)
	}
}

// The detail view was extended from a handful of headline numbers to the
// groups of fields the platform captures but the CLI never showed: the price
// contract, cache pricing, availability windows, probe and authenticity
// scores, risk, and the staged pending price. These tests pin what each group
// renders, in the same style as the measured-offer TPS tests above.

// renderModelDetail renders the detail block of one offer and returns the text,
// so a test asserts on what an operator sees rather than on the struct feeding it.
func renderModelDetail(t *testing.T, m api.MarketplaceModel) string {
	t.Helper()
	var buf bytes.Buffer
	w := render.New(render.Options{Format: render.FormatTable, Out: &buf})
	w.Detail("", modelDetailFields(&m, w))
	return buf.String()
}

// detailValue returns the rendered value of one label. Rows are matched on the
// label followed by tabwriter's minimum padding, so "Availability" does not
// match "Availability (probes)".
func detailValue(t *testing.T, block, label string) string {
	t.Helper()
	for _, line := range strings.Split(block, "\n") {
		if !strings.HasPrefix(line, label+"  ") {
			continue
		}
		return strings.TrimSpace(line[len(label):])
	}
	t.Fatalf("the detail block has no %q row:\n%s", label, block)
	return ""
}

// detailHasRow reports whether a label is rendered at all, for the rows that are
// only shown when the platform reports something.
func detailHasRow(block, label string) bool {
	for _, line := range strings.Split(block, "\n") {
		if strings.HasPrefix(line, label+"  ") {
			return true
		}
	}
	return false
}

func TestModelDetailRendersMeasuredAndUnmeasuredSpeed(t *testing.T) {
	measured := renderModelDetail(t, api.MarketplaceModel{
		ModelName: "measured", OutputTokensPerSecond: 124.53, OutputSpeedSamples: 42,
	})
	if got, want := detailValue(t, measured, "Output speed"), "124.5 tok/s from 42 samples"; got != want {
		t.Errorf("measured offer renders output speed %q, want %q", got, want)
	}

	// An unmeasured offer is not a slow one: it has no measurement at all.
	unmeasured := renderModelDetail(t, api.MarketplaceModel{ModelName: "unmeasured"})
	if got, want := detailValue(t, unmeasured, "Output speed"), "not measured"; got != want {
		t.Errorf("unmeasured offer renders output speed %q, want %q", got, want)
	}
}

func TestModelDetailRendersPricingContract(t *testing.T) {
	m := api.MarketplaceModel{
		PriceCurrency:        "CNY",
		PricingAuthoritative: true,
		PriceContractVersion: 3,
		PriceMultiplier:      1.5,
		PricingStrategy:      "official_ratio",
		PricingSource:        "provider",
	}
	got := detailValue(t, renderModelDetail(t, m), "Pricing contract")
	want := "authoritative, contract v3, multiplier x1.5000, strategy official_ratio, source provider, no contract reference"
	if got != want {
		t.Errorf("Pricing contract = %q, want %q", got, want)
	}

	// A price the platform has not settled must not read as settled.
	m.PricingAuthoritative = false
	m.PriceContractVersion = 0
	m.PriceMultiplier = 0
	got = detailValue(t, renderModelDetail(t, m), "Pricing contract")
	if !strings.HasPrefix(got, "not authoritative") {
		t.Errorf("non-authoritative price renders %q, want it to start with %q", got, "not authoritative")
	}
}

func TestModelDetailRendersPriceUnits(t *testing.T) {
	block := renderModelDetail(t, api.MarketplaceModel{
		PriceCurrency: "CNY", InputPrice: 0.14, OutputPrice: 0.56, FixedPrice: 0,
		OfficialInputPrice: 0.15, OfficialOutputPrice: 0.6,
	})
	if got, want := detailValue(t, block, "Input price"), "0.1400 CNY / 1M tokens"; got != want {
		t.Errorf("Input price = %q, want %q", got, want)
	}
	if got, want := detailValue(t, block, "Output price"), "0.5600 CNY / 1M tokens"; got != want {
		t.Errorf("Output price = %q, want %q", got, want)
	}
	if got, want := detailValue(t, block, "Official input"), "0.1500 CNY / 1M tokens"; got != want {
		t.Errorf("Official input = %q, want %q", got, want)
	}
}

func TestModelDetailRendersCachePricing(t *testing.T) {
	block := renderModelDetail(t, api.MarketplaceModel{
		PriceCurrency:               "CNY",
		SupportsCacheRead:           true,
		CacheReadPrice:              0.0028,
		EffectiveCacheReadPrice:     0.0035,
		SupportsCacheCreation:       true,
		CacheCreationPrice:          0.14,
		EffectiveCacheCreationPrice: 0.14,
		CacheCreationPrice1h:        0.28,
		CachePricingAuthoritative:   true,
		CacheReadPriceCustom:        true,
		CacheHitRate:                83.6,
		CacheHitRateWindowSeconds:   86400,
		CacheHitRateComputedAt:      1796112113,
	})
	if got, want := detailValue(t, block, "Cache read"), "0.0028 CNY / 1M tokens, effective 0.0035 CNY / 1M tokens"; got != want {
		t.Errorf("Cache read = %q, want %q", got, want)
	}
	if got, want := detailValue(t, block, "Cache creation"), "0.1400 CNY / 1M tokens"; got != want {
		t.Errorf("Cache creation = %q, want %q", got, want)
	}
	if got, want := detailValue(t, block, "Cache creation 1h"), "0.2800 CNY / 1M tokens"; got != want {
		t.Errorf("Cache creation 1h = %q, want %q", got, want)
	}
	if got, want := detailValue(t, block, "Cache pricing"), "authoritative, read price set explicitly by the provider"; got != want {
		t.Errorf("Cache pricing = %q, want %q", got, want)
	}
	if got := detailValue(t, block, "Cache hit rate"); !strings.HasPrefix(got, "83.6% over 1d, computed ") {
		t.Errorf("Cache hit rate = %q, want the rate, its window and when it was computed", got)
	}

	// An offer without cache creation support has no cache-creation price. That
	// is not a price of zero, and the row must not read 0.0000.
	unsupported := renderModelDetail(t, api.MarketplaceModel{SupportsCacheRead: true})
	if got, want := detailValue(t, unsupported, "Cache creation"), "not supported by this offer"; got != want {
		t.Errorf("unsupported cache creation = %q, want %q", got, want)
	}
}

func TestModelDetailRendersAvailabilityWindows(t *testing.T) {
	buckets := []api.Availability{
		{BucketTime: 1000, BucketSeconds: 1800, Availability: 100, Successes: 772, Total: 772},
		{BucketTime: 2800, BucketSeconds: 1800, Availability: 100, Successes: 668, Total: 668},
		{BucketTime: 4600, BucketSeconds: 1800, Availability: 100, Successes: 220, Total: 220},
	}
	block := renderModelDetail(t, api.MarketplaceModel{
		Availability:       0,
		AvailabilityWindow: buckets,
		Availability24h:    []api.Availability{{BucketTime: 0, BucketSeconds: 3600, Successes: 99, Total: 100}},
		Availability7d:     []api.Availability{{BucketTime: 0, BucketSeconds: 86400, Successes: 100, Total: 100}},
	})
	if got, want := detailValue(t, block, "Availability"), "0.0% (reported)"; got != want {
		t.Errorf("Availability = %q, want %q", got, want)
	}
	want := "100.0% (1660/1660 probes) over 1h30m in 3 buckets of 30m"
	if got := detailValue(t, block, "Availability (probes)"); got != want {
		t.Errorf("Availability (probes) = %q, want %q", got, want)
	}
	if got := detailValue(t, block, "Availability 24h"); !strings.HasPrefix(got, "99.0% (99/100 probes)") {
		t.Errorf("Availability 24h = %q, want it to carry the probe counts", got)
	}
	if got := detailValue(t, block, "Availability 7d"); !strings.HasPrefix(got, "100.0% (100/100 probes)") {
		t.Errorf("Availability 7d = %q, want it to carry the probe counts", got)
	}

	// A window the platform did not report renders nothing rather than a dash.
	if detailHasRow(block, "Availability realtime") {
		t.Error("an unreported realtime window should render no row")
	}
}

func TestAvailabilitySummaryWeightsByProbes(t *testing.T) {
	// Mean of the two buckets would be 45%; the weighted rate the platform
	// actually served is 9 of 11 probes.
	got := availabilitySummary([]api.Availability{
		{BucketTime: 0, BucketSeconds: 60, Availability: 90, Successes: 9, Total: 10},
		{BucketTime: 60, BucketSeconds: 60, Availability: 0, Successes: 0, Total: 1},
	})
	if !strings.HasPrefix(got, "81.8% (9/11 probes)") {
		t.Errorf("availabilitySummary = %q, want it weighted by probes, not buckets", got)
	}
	if got := availabilitySummary(nil); got != "" {
		t.Errorf("availabilitySummary(nil) = %q, want an empty string", got)
	}
}

func TestModelDetailRendersProbeScoreWithItsSampleCount(t *testing.T) {
	block := renderModelDetail(t, api.MarketplaceModel{
		ProbeScore: 68.995, ProbeScoreAvailable: true, ProbeScoreCount: 2,
	})
	if got, want := detailValue(t, block, "Probe score"), "69.0 from 2 external probes"; got != want {
		t.Errorf("Probe score = %q, want %q", got, want)
	}

	builtin := renderModelDetail(t, api.MarketplaceModel{
		ProbeScore: 100, ProbeScoreAvailable: true, ProbeScoreBuiltin: true,
	})
	if got, want := detailValue(t, builtin, "Probe score"), "100.0, built-in probes, count not reported"; got != want {
		t.Errorf("Probe score without a count = %q, want %q", got, want)
	}

	unavailable := renderModelDetail(t, api.MarketplaceModel{})
	if got, want := detailValue(t, unavailable, "Probe score"), "not available"; got != want {
		t.Errorf("Probe score = %q, want %q", got, want)
	}
	if got, want := detailValue(t, unavailable, "Authenticity score"), "not available"; got != want {
		t.Errorf("Authenticity score = %q, want %q", got, want)
	}
}

func TestModelDetailRendersProbeResultsBySource(t *testing.T) {
	block := renderModelDetail(t, api.MarketplaceModel{
		ProbeResults: map[string]api.ProbeResult{
			"bazaarlink_local": {
				Status: "passed", Verdict: "matched", Score: 88.5, ScoreAvailable: true,
				DetectedModel: "deepseek-v4.1-flash-1017", LatencyMs: 812, UpdatedTime: 1796112113,
			},
			"external": {Status: "failed", Error: "upstream refused", ModelReplacementRisk: true},
		},
	})
	got := detailValue(t, block, "Probe bazaarlink_local")
	want := "passed, verdict matched, score 88.5, detected deepseek-v4.1-flash-1017, 812 ms, last 2026-12-01 03:01:53"
	if got != want {
		t.Errorf("Probe bazaarlink_local = %q, want %q", got, want)
	}
	if got := detailValue(t, block, "Probe external"); !strings.Contains(got, "model replacement risk") || !strings.Contains(got, "error: upstream refused") {
		t.Errorf("Probe external = %q, want the error and the replacement risk", got)
	}
}

func TestModelDetailRendersRiskAndListingLocks(t *testing.T) {
	block := renderModelDetail(t, api.MarketplaceModel{
		RiskSummary: api.ProviderRiskModel{
			WindowMinutes: 10, ErrorCount: 1, SuccessCount: 368, ObservedCount: 369,
			ErrorRate: 0.0029, BadWindowCount: 0, EvaluatedWindowCount: 3,
			HTTPCode: 499, ErrorType: "openai_error", ErrorCode: "incomplete_stream",
			LatestErrorAt: 1796112010, RiskLevel: "medium",
		},
		ReviewReason:     "model description must not be empty",
		IsOfficialLocked: true,
	})
	if got, want := detailValue(t, block, "Risk"), "medium, over a 10m window, 0.29% errors (1/369 observed), 0 of 3 windows bad, last error 2026-12-01 03:00:10 (http 499, openai_error, incomplete_stream)"; got != want {
		t.Errorf("Risk = %q, want %q", got, want)
	}
	if got, want := detailValue(t, block, "Review reason"), "model description must not be empty"; got != want {
		t.Errorf("Review reason = %q, want %q", got, want)
	}
	if got, want := detailValue(t, block, "Listing locks"), "official flag locked"; got != want {
		t.Errorf("Listing locks = %q, want %q", got, want)
	}

	quiet := renderModelDetail(t, api.MarketplaceModel{})
	if got, want := detailValue(t, quiet, "Risk"), "none reported"; got != want {
		t.Errorf("Risk = %q, want %q", got, want)
	}
	if got, want := detailValue(t, quiet, "Listing locks"), "none"; got != want {
		t.Errorf("Listing locks = %q, want %q", got, want)
	}
}

func TestModelDetailRendersPendingPrice(t *testing.T) {
	block := renderModelDetail(t, api.MarketplaceModel{
		PriceCurrency:               "CNY",
		PendingPriceContractVersion: 235, PendingInputPrice: 0.072, PendingOutputPrice: 0.2877,
		PendingPriceCurrency: "CNY", PendingPriceReviewStatus: 1, PendingPriceRequestedAt: 1796117070,
	})
	if got, want := detailValue(t, block, "Pending price"), "contract v235, in 0.0720 CNY / 1M tokens, out 0.2877 CNY / 1M tokens"; got != want {
		t.Errorf("Pending price = %q, want %q", got, want)
	}
	if got := detailValue(t, block, "Pending price state"); !strings.HasPrefix(got, "review status 1, requested ") || !strings.HasSuffix(got, "no effective time set") {
		t.Errorf("Pending price state = %q, want the review status, request time and the missing effective time", got)
	}

	// Most offers have nothing staged, and then there is nothing to show.
	settled := renderModelDetail(t, api.MarketplaceModel{})
	if detailHasRow(settled, "Pending price") {
		t.Error("an offer with no pending contract should render no pending rows")
	}
}

func TestModelDetailRendersOfficialChannelAndReference(t *testing.T) {
	block := renderModelDetail(t, api.MarketplaceModel{
		PriceCurrency:     "CNY",
		OfficialChannelID: 5, OfficialChannelName: "DeepSeek", OfficialModelID: 90,
		OfficialSupplyKeyCount: 87, OfficialSupplyProviderCount: 2,
		OfficialPriceReference: api.OfficialPriceReference{
			Provider: "deepseek", Model: "deepseek-flash", Unit: "per_million_tokens",
			Currency: "USD", RateTier: "peak", Region: "global",
			VerifiedAt: "2026-11-10", EffectiveAt: "2026-09-10T04:00:00Z",
			SourceURL: "https://api-docs.deepseek.com/quick_start/pricing/",
		},
	})
	want := "DeepSeek (channel 5), official model 90, 87 official keys from 2 providers"
	if got := detailValue(t, block, "Official channel"); got != want {
		t.Errorf("Official channel = %q, want %q", got, want)
	}
	want = "deepseek deepseek-flash, per 1M tokens, USD, tier peak, region global, verified 2026-11-10, effective 2026-09-10T04:00:00Z, https://api-docs.deepseek.com/quick_start/pricing/"
	if got := detailValue(t, block, "Official price reference"); got != want {
		t.Errorf("Official price reference = %q, want %q", got, want)
	}
}

func TestModelDetailDoesNotDumpTheContractReferenceJSON(t *testing.T) {
	// The platform sends the price contract reference as a JSON document of the
	// same official price already rendered above it. Printing the blob twice
	// teaches the operator to skip both, so it is only rendered when it differs.
	doc := `{"provider":"deepseek","model":"deepseek-flash","unit":"per_million_tokens","currency":"USD"}`
	same := renderModelDetail(t, api.MarketplaceModel{
		PriceContractReference: doc,
		OfficialPriceReference: api.OfficialPriceReference{
			Provider: "deepseek", Model: "deepseek-flash", Unit: "per_million_tokens", Currency: "USD",
		},
	})
	if detailHasRow(same, "Contract reference") {
		t.Errorf("an identical contract reference should not be rendered twice: %s", same)
	}

	differing := renderModelDetail(t, api.MarketplaceModel{
		PriceContractReference: `{"provider":"azure","model":"gpt-6"}`,
		OfficialPriceReference: api.OfficialPriceReference{Provider: "deepseek", Model: "deepseek-flash"},
	})
	if got := detailValue(t, differing, "Contract reference"); got != "azure gpt-6" {
		t.Errorf("Contract reference = %q, want the decoded document, not the raw JSON", got)
	}
}

func TestModelDetailOmitsInternalBookkeeping(t *testing.T) {
	block := renderModelDetail(t, api.MarketplaceModel{
		ProviderLogo:           "https://cdn.example.invalid/logo.png",
		IsPublic:               true,
		ReferenceContextLength: 424242,
		DetailPath:             "/internal/detail/path",
		Protocol:               "internal-protocol-token",
		ProviderID:             "777777",
		ParamsDoc:              "https://docs.example.invalid/params",
	})
	for _, unwanted := range []string{
		"https://cdn.example.invalid/logo.png",
		"424242",
		"/internal/detail/path",
		"internal-protocol-token",
		"777777",
	} {
		if strings.Contains(block, unwanted) {
			t.Errorf("the detail view renders %q, which carries no operator meaning: %s", unwanted, block)
		}
	}
	// The parameter documentation link is the one piece of that group an
	// operator would actually follow.
	if got, want := detailValue(t, block, "Params doc"), "https://docs.example.invalid/params"; got != want {
		t.Errorf("Params doc = %q, want %q", got, want)
	}
}

func TestModelListRendersCacheReadPrice(t *testing.T) {
	cols := modelColumns()
	index := -1
	for i, c := range cols {
		if c.Title == "CACHE/M" {
			index = i
		}
	}
	if index < 0 {
		t.Fatalf("the catalogue table has no CACHE/M column: %v", cols)
	}
	rows := modelRows([]api.MarketplaceModel{
		{ModelName: "read", CacheReadPrice: 0.0028, EffectiveCacheReadPrice: 0.0035, SupportsCacheRead: true},
		{ModelName: "listed-only", CacheReadPrice: 0.065},
		{ModelName: "no-cache"},
	})
	if got, want := rows[0][index], "0.0035"; got != want {
		t.Errorf("effective cache price = %q, want %q", got, want)
	}
	if got, want := rows[1][index], "0.0650"; got != want {
		t.Errorf("cache price without an effective value = %q, want %q", got, want)
	}
	if got, want := rows[2][index], "-"; got != want {
		t.Errorf("an offer with no cache read price = %q, want %q", got, want)
	}
}

func TestModelListRendersProbeScoreWithItsCount(t *testing.T) {
	cols := modelColumns()
	index := -1
	for i, c := range cols {
		if c.Title == "PROBE" {
			index = i
		}
	}
	if index < 0 {
		t.Fatalf("the catalogue table has no PROBE column: %v", cols)
	}
	rows := modelRows([]api.MarketplaceModel{
		{ModelName: "scored", ProbeScore: 68.995, ProbeScoreCount: 2, ProbeScoreAvailable: true},
		{ModelName: "score-no-count", ProbeScore: 100, ProbeScoreAvailable: true, ProbeScoreBuiltin: true},
		{ModelName: "unprobed"},
	})
	if got, want := rows[0][index], "69.0/2"; got != want {
		t.Errorf("scored offer = %q, want %q", got, want)
	}
	// The count is part of the cell because a score without it is misleading;
	// zero says the platform recorded no count rather than hiding the fact.
	if got, want := rows[1][index], "100.0/0"; got != want {
		t.Errorf("score with no recorded count = %q, want %q", got, want)
	}
	if got, want := rows[2][index], "-"; got != want {
		t.Errorf("unprobed offer = %q, want %q", got, want)
	}
}

func TestSpanString(t *testing.T) {
	cases := map[int64]string{
		0:     "-",
		60:    "1m",
		1800:  "30m",
		5400:  "1h30m",
		86400: "1d",
		90061: "1d1h",
	}
	for seconds, want := range cases {
		if got := spanString(seconds); got != want {
			t.Errorf("spanString(%d) = %q, want %q", seconds, got, want)
		}
	}
}
