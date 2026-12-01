package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Apothic-AI/subrouterctl/internal/render"
	"github.com/Apothic-AI/subrouterctl/pkg/api"
)

func newModelCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "model",
		Short: "Search the model directory",
	}
	cmd.AddCommand(
		newModelListCommand(),
		newModelShowCommand(),
		newModelPricingCommand(),
		newModelOptionsCommand(),
		newModelSubrouterCommand(),
	)
	return cmd
}

func newModelListCommand() *cobra.Command {
	var (
		lf         listFlags
		category   string
		providerID int
	)
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List marketplace models with their prices",
		Long: `List the public model directory.

--search is sent to the server as a keyword filter. --sort is applied locally,
so it fetches every matching page before ordering.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, _, err := client()
			if err != nil {
				return err
			}
			w := writer()
			ctx, cancel := ctx()
			defer cancel()

			models, err := fetchModels(ctx, cl, lf, category, providerID)
			if err != nil {
				return err
			}
			models = api.FilterModels(models, lf.search)
			api.SortModels(models, lf.sort, lf.desc())
			if w.IsStructured() {
				return w.Structured(map[string]any{"total": len(models), "items": models})
			}
			w.Table(modelColumns(), lf.applyLimit(modelRows(models)))
			return nil
		},
	}
	lf.add(cmd, "model")
	f := cmd.Flags()
	f.StringVar(&category, "category", "", "filter by category")
	f.IntVar(&providerID, "provider-id", 0, "filter by provider id")
	return cmd
}

// fetchModels loads models, walking pages when a local sort is requested.
func fetchModels(ctx context.Context, cl *api.Client, lf listFlags, category string, providerID int) ([]api.MarketplaceModel, error) {
	size := lf.pageSize
	if size <= 0 {
		size = 50
	}
	q := api.ModelQuery{Keyword: lf.search, Category: category, ProviderID: providerID, PageSize: size}
	if lf.sort == "" {
		q.Page = lf.page
		page, err := cl.ListMarketplaceModels(ctx, q)
		if err != nil {
			return nil, err
		}
		return page.Items, nil
	}
	// A local sort needs every page, so fetch them in parallel.
	q.Page = 1
	first, err := cl.ListMarketplaceModels(ctx, q)
	if err != nil {
		return nil, err
	}
	all := first.Items
	pages := 1
	if first.Total > size {
		pages = (first.Total + size - 1) / size
	}
	if pages > 1 {
		rest, err := concurrentPages(ctx, pages-1, 4, func(ctx context.Context, page int) ([]api.MarketplaceModel, int, error) {
			p := q
			p.Page = page + 1
			res, err := cl.ListMarketplaceModels(ctx, p)
			if err != nil {
				return nil, 0, err
			}
			return res.Items, res.Total, nil
		})
		if err != nil {
			return nil, err
		}
		all = append(all, rest...)
	}
	return all, nil
}

func newModelShowCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "show <id>",
		Short: "Show one marketplace model",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, _, err := client()
			if err != nil {
				return err
			}
			w := writer()
			ctx, cancel := ctx()
			defer cancel()

			id, err := strconv.Atoi(args[0])
			if err != nil {
				return fmt.Errorf("id must be a number, got %q", args[0])
			}
			m, err := cl.GetMarketplaceModel(ctx, id)
			if err != nil {
				return err
			}
			if w.IsStructured() {
				return w.Structured(m)
			}
			w.Detail("Model "+m.ModelName, modelDetailFields(m, w))
			return nil
		},
	}
}

func newModelPricingCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "pricing",
		Short: "Show the public price sheet",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, _, err := client()
			if err != nil {
				return err
			}
			w := writer()
			ctx, cancel := ctx()
			defer cancel()

			pricing, err := cl.GetPricing(ctx)
			if err != nil {
				return err
			}
			if w.IsStructured() {
				return w.Structured(pricing)
			}
			w.Plain("%v", pricing)
			return nil
		},
	}
}

func newModelOptionsCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "options",
		Short: "List every model name the marketplace offers",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, _, err := client()
			if err != nil {
				return err
			}
			w := writer()
			ctx, cancel := ctx()
			defer cancel()

			opts, err := cl.GetModelOptions(ctx)
			if err != nil {
				return err
			}
			if w.IsStructured() {
				return w.Structured(opts)
			}
			w.Plain("%v", opts)
			return nil
		},
	}
}

func newModelSubrouterCommand() *cobra.Command {
	var lf listFlags
	cmd := &cobra.Command{
		Use:   "routing",
		Short: "List the smart-routing models and their provider offers",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, _, err := client()
			if err != nil {
				return err
			}
			w := writer()
			ctx, cancel := ctx()
			defer cancel()

			models, err := cl.GetSubrouterModels(ctx)
			if err != nil {
				return err
			}
			if lf.search != "" {
				q := strings.ToLower(lf.search)
				filtered := models[:0]
				for _, m := range models {
					hay := strings.ToLower(m.ModelName + " " + m.Category)
					for _, p := range m.Providers {
						hay += " " + strings.ToLower(p.ProviderSlug+" "+p.ProviderName)
					}
					if strings.Contains(hay, q) {
						filtered = append(filtered, m)
					}
				}
				models = filtered
			}
			api.SortSubrouterModels(models, lf.sort, lf.desc())
			if w.IsStructured() {
				return w.Structured(models)
			}
			rows := make([][]string, 0, len(models))
			for _, m := range models {
				providers := make([]string, 0, len(m.Providers))
				for _, p := range m.Providers {
					providers = append(providers, p.ProviderSlug)
				}
				rows = append(rows, []string{
					m.ModelName,
					orDash(m.Category),
					strconv.Itoa(m.ProviderCount),
					fmt.Sprintf("%.4f", m.MinInputPrice),
					fmt.Sprintf("%.4f", m.MinOutputPr),
					strings.Join(providers, ", "),
				})
			}
			w.Table([]render.Column{
				{Title: "MODEL"}, {Title: "CATEGORY"}, {Title: "PROVIDERS", Align: render.AlignRight},
				{Title: "IN/M", Align: render.AlignRight}, {Title: "OUT/M", Align: render.AlignRight},
				{Title: "ROUTES"},
			}, lf.applyLimit(rows))
			return nil
		},
	}
	lf.add(cmd, "model")
	return cmd
}

// modelColumns is the column layout of the model directory.
func modelColumns() []render.Column {
	return []render.Column{
		{Title: "MODEL"}, {Title: "PROVIDER"}, {Title: "CATEGORY"},
		{Title: "IN/M", Align: render.AlignRight}, {Title: "OUT/M", Align: render.AlignRight},
		{Title: "CACHE/M", Align: render.AlignRight},
		{Title: "CCY"}, {Title: "UPTIME", Align: render.AlignRight},
		{Title: "RATING", Align: render.AlignRight}, {Title: "CTX", Align: render.AlignRight},
		{Title: "TPS", Align: render.AlignRight}, {Title: "PROBE", Align: render.AlignRight},
	}
}

// modelRows renders model rows for the model table.
func modelRows(models []api.MarketplaceModel) [][]string {
	rows := make([][]string, 0, len(models))
	for _, m := range models {
		rows = append(rows, []string{
			m.ModelName,
			orDash(m.ProviderName),
			orDash(m.Category),
			fmt.Sprintf("%.4f", m.InputPrice),
			fmt.Sprintf("%.4f", m.OutputPrice),
			cacheReadCell(m),
			orDash(m.PriceCurrency),
			fmt.Sprintf("%.1f%%", m.Availability),
			fmt.Sprintf("%.2f", m.Rating),
			strconv.Itoa(m.ContextLength),
			tpsCell(m.OutputTokensPerSecond, m.OutputSpeedSamples),
			probeCell(m),
		})
	}
	return rows
}

// tpsCell renders a platform-measured output speed in tokens per second.
//
// The platform reports no speed for an offer it has not measured, and then
// both the figure and the sample count are absent. That is a dash, not 0.0:
// an unmeasured offer is not a slow one.
func tpsCell(tps float64, samples int) string {
	if samples <= 0 && tps <= 0 {
		return "-"
	}
	if tps <= 0 {
		return fmt.Sprintf("0.0/%d", samples)
	}
	return fmt.Sprintf("%.1f", tps)
}

// tpsDetail renders the speed together with the number of samples behind it.
func tpsDetail(tps float64, samples int) string {
	if samples <= 0 && tps <= 0 {
		return "not measured"
	}
	return fmt.Sprintf("%.1f tok/s from %d samples", tps, samples)
}

// modelDetailFields is the key/value block behind `model show`.
//
// It is a function so that the field set can be asserted without a live API,
// and so that groups of related platform fields can be collapsed into one
// readable line instead of one row per field.
//
// Three rules hold throughout:
//
//   - A price carries its unit and its currency. Every price the platform lists
//     is per million tokens, and "0.1400" on its own does not say that.
//   - No bare booleans. A flag is folded into the line whose meaning it
//     modifies, because a row reading "true" is not something an operator can
//     act on.
//   - A score is never shown without the number of samples behind it.
func modelDetailFields(m *api.MarketplaceModel, w *render.Writer) []render.Field {
	ccy := m.PriceCurrency
	f := []render.Field{
		{Label: "Id", Value: m.ID.String()},
		{Label: "Provider", Value: orDash(m.ProviderName)},
		{Label: "Provider slug", Value: orDash(m.ProviderSlug)},
		{Label: "Upstream model", Value: orDash(m.UpstreamModel)},
		{Label: "Category", Value: orDash(m.Category)},
		{Label: "Billing mode", Value: orDash(m.BillingMode)},
		{Label: "Billing expr", Value: billingExpr(m)},
		{Label: "Region", Value: orDash(m.Region)},
		{Label: "Routing mode", Value: orDash(m.RoutingMode)},
		{Label: "Pricing contract", Value: pricingContract(m)},
	}
	if v := contractReference(m); v != "" {
		f = append(f, render.Field{Label: "Contract reference", Value: v})
	}
	f = append(f,
		render.Field{Label: "Input price", Value: priceUnit(m.InputPrice, ccy)},
		render.Field{Label: "Output price", Value: priceUnit(m.OutputPrice, ccy)},
		render.Field{Label: "Fixed price", Value: priceUnit(m.FixedPrice, ccy)},
		render.Field{Label: "Official input", Value: priceUnit(m.OfficialInputPrice, ccy)},
		render.Field{Label: "Official output", Value: priceUnit(m.OfficialOutputPrice, ccy)},
		render.Field{Label: "Official fixed", Value: priceUnit(m.OfficialFixedPrice, ccy)},
		render.Field{Label: "Official cache read", Value: priceUnit(m.OfficialCacheReadPrice, ccy)},
		render.Field{Label: "Official cache creation", Value: priceUnit(m.OfficialCacheCreationPrice, ccy)},
		render.Field{Label: "Official cache creation 1h", Value: priceUnit(m.OfficialCacheCreation1h, ccy)},
		render.Field{Label: "Official channel", Value: officialChannel(m)},
		render.Field{Label: "Official price reference", Value: officialReference(m)},
		render.Field{Label: "Cache read", Value: cachePrice(m.SupportsCacheRead, m.CacheReadPrice, m.EffectiveCacheReadPrice, ccy)},
		render.Field{Label: "Cache creation", Value: cachePrice(m.SupportsCacheCreation, m.CacheCreationPrice, m.EffectiveCacheCreationPrice, ccy)},
		render.Field{Label: "Cache creation 1h", Value: cachePrice(m.SupportsCacheCreation, m.CacheCreationPrice1h, m.EffectiveCacheCreationPrice1h, ccy)},
		render.Field{Label: "Cache pricing", Value: cachePricing(m)},
		render.Field{Label: "Cache hit rate", Value: cacheHitRate(m, w)},
		render.Field{Label: "Context length", Value: strconv.Itoa(m.ContextLength)},
	)
	f = append(f, availabilityFields(m)...)
	f = append(f,
		render.Field{Label: "Average latency", Value: fmt.Sprintf("%.0f ms", m.AvgLatency)},
		render.Field{Label: "Output speed", Value: tpsDetail(m.OutputTokensPerSecond, m.OutputSpeedSamples)},
		render.Field{Label: "Median TTFT", Value: fmt.Sprintf("%.0f ms", m.MedianTTFT)},
	)
	f = append(f, probeFields(m, w)...)
	f = append(f,
		render.Field{Label: "Risk", Value: riskLine(m, w)},
		render.Field{Label: "Review reason", Value: orDash(m.ReviewReason)},
		render.Field{Label: "Listing locks", Value: listingLocks(m)},
		render.Field{Label: "Rating", Value: fmt.Sprintf("%.2f", m.Rating)},
		render.Field{Label: "Traffic", Value: traffic(m)},
		render.Field{Label: "Last call", Value: w.Time(m.LastCallTime)},
		render.Field{Label: "Updated", Value: w.Time(m.UpdatedTime)},
		render.Field{Label: "Endpoints", Value: orDash(m.Endpoints)},
		render.Field{Label: "Description", Value: orDash(m.Description)},
		render.Field{Label: "Features", Value: orDash(m.Features)},
		render.Field{Label: "Params doc", Value: orDash(m.ParamsDoc)},
	)
	return append(f, pendingPriceFields(m, w)...)
}

// priceUnit renders a price with the currency and the unit it is quoted in.
func priceUnit(price float64, currency string) string {
	if currency == "" {
		return fmt.Sprintf("%.4f / 1M tokens", price)
	}
	return fmt.Sprintf("%.4f %s / 1M tokens", price, currency)
}

// billingExpr renders the price expression together with the flags that change
// how it is billed: an expression alone does not say it is tiered or per call.
func billingExpr(m *api.MarketplaceModel) string {
	var flags []string
	if m.IsTieredExpr {
		flags = append(flags, "tiered")
	}
	if m.IsPerCall {
		flags = append(flags, "per call")
	}
	switch {
	case m.BillingExpr != "" && len(flags) > 0:
		return m.BillingExpr + " (" + strings.Join(flags, ", ") + ")"
	case m.BillingExpr != "":
		return m.BillingExpr
	case len(flags) > 0:
		return strings.Join(flags, ", ")
	default:
		return "-"
	}
}

// pricingContract says whether this price is settled and which contract version
// it belongs to. An operator comparing offers needs to know whether the number
// in front of them is authoritative or still provisional.
func pricingContract(m *api.MarketplaceModel) string {
	parts := []string{"not authoritative"}
	if m.PricingAuthoritative {
		parts[0] = "authoritative"
	}
	if m.PriceContractVersion > 0 {
		parts = append(parts, fmt.Sprintf("contract v%d", m.PriceContractVersion))
	}
	if m.PriceMultiplier != 0 && m.PriceMultiplier != 1 {
		parts = append(parts, fmt.Sprintf("multiplier x%.4f", m.PriceMultiplier))
	}
	if m.PricingStrategy != "" {
		parts = append(parts, "strategy "+m.PricingStrategy)
	}
	if m.PricingSource != "" {
		parts = append(parts, "source "+m.PricingSource)
	}
	if m.PriceContractReference == "" {
		parts = append(parts, "no contract reference")
	}
	return strings.Join(parts, ", ")
}

// officialReference renders the official catalogue price this offer is
// referenced against: which catalogue price it is, at what rate tier, and where
// the platform verified it. That provenance is what makes an official price
// comparable rather than just another number.
func officialReference(m *api.MarketplaceModel) string {
	if line := officialReferenceLine(&m.OfficialPriceReference); line != "" {
		return line
	}
	if line := contractReferenceLine(m); line != "" {
		return line
	}
	return "-"
}

// contractReference is the separate row for the raw price-contract document,
// present only when it says something the structured official reference does
// not. In every payload observed the two carry the same document, and printing
// the same line twice teaches the operator to skip both.
func contractReference(m *api.MarketplaceModel) string {
	line := contractReferenceLine(m)
	if line == "" || line == officialReferenceLine(&m.OfficialPriceReference) {
		return ""
	}
	return line
}

// contractReferenceLine decodes PriceContractReference, which the platform
// sends as a JSON string of the official price document the contract was
// derived from, and summarises it. A raw 400-character JSON blob on one line is
// not readable, so it is truncated only when it does not decode.
func contractReferenceLine(m *api.MarketplaceModel) string {
	if m.PriceContractReference == "" {
		return ""
	}
	var ref api.OfficialPriceReference
	if err := json.Unmarshal([]byte(m.PriceContractReference), &ref); err != nil {
		return render.Truncate(m.PriceContractReference, 120)
	}
	return officialReferenceLine(&ref)
}

// officialReferenceLine summarises an official price document.
func officialReferenceLine(r *api.OfficialPriceReference) string {
	parts := make([]string, 0, 8)
	if name := strings.TrimSpace(r.Provider + " " + r.Model); name != "" {
		parts = append(parts, name)
	}
	if r.Unit != "" {
		parts = append(parts, unitWords(r.Unit))
	}
	if r.Currency != "" {
		parts = append(parts, r.Currency)
	}
	if r.RateTier != "" {
		parts = append(parts, "tier "+r.RateTier)
	}
	if r.Region != "" {
		parts = append(parts, "region "+r.Region)
	}
	if r.PeakInputPrice > 0 || r.PeakOutputPrice > 0 {
		parts = append(parts, fmt.Sprintf("peak in %.4f / out %.4f", r.PeakInputPrice, r.PeakOutputPrice))
	}
	if r.VerifiedAt != "" {
		parts = append(parts, "verified "+r.VerifiedAt)
	}
	if r.EffectiveAt != "" {
		parts = append(parts, "effective "+r.EffectiveAt)
	}
	if r.SourceURL != "" {
		parts = append(parts, r.SourceURL)
	}
	return strings.Join(parts, ", ")
}

// unitWords turns the platform's unit token into words.
func unitWords(unit string) string {
	if unit == "per_million_tokens" {
		return "per 1M tokens"
	}
	return strings.ReplaceAll(unit, "_", " ")
}

// officialChannel renders the official channel this offer is linked to and how
// much official supply stands behind it. Supply count is a trust signal: an
// offer resting on two keys is not the same bet as one resting on a single key.
func officialChannel(m *api.MarketplaceModel) string {
	if m.OfficialChannelID == 0 && m.OfficialChannelName == "" && m.OfficialSupplyKeyCount == 0 {
		return "not linked to an official channel"
	}
	out := orDash(m.OfficialChannelName)
	if m.OfficialChannelID > 0 {
		out += fmt.Sprintf(" (channel %d)", m.OfficialChannelID)
	}
	if m.OfficialModelID > 0 {
		out += fmt.Sprintf(", official model %d", m.OfficialModelID)
	}
	if m.OfficialSupplyKeyCount > 0 {
		out += fmt.Sprintf(", %d official keys from %d providers", m.OfficialSupplyKeyCount, m.OfficialSupplyProviderCount)
	}
	return out
}

// cachePrice renders one cache price with the effective price the platform will
// actually bill, when that differs from the listed one.
//
// An offer that does not support the cache kind has no cache price, which is
// not a price of zero: it says so rather than printing 0.0000.
func cachePrice(supported bool, listed, effective float64, currency string) string {
	if !supported {
		return "not supported by this offer"
	}
	out := priceUnit(listed, currency)
	if effective > 0 && effective != listed {
		out += ", effective " + priceUnit(effective, currency)
	}
	return out
}

// cachePricing says whether cache prices are authoritative, and whether the
// provider set them explicitly or they were derived from the official reference.
func cachePricing(m *api.MarketplaceModel) string {
	parts := []string{"not authoritative"}
	if m.CachePricingAuthoritative {
		parts[0] = "authoritative"
	}
	switch {
	case m.CacheReadPriceCustom && m.CacheCreationPriceCustom:
		parts = append(parts, "read and creation prices set explicitly by the provider")
	case m.CacheReadPriceCustom:
		parts = append(parts, "read price set explicitly by the provider")
	case m.CacheCreationPriceCustom:
		parts = append(parts, "creation price set explicitly by the provider")
	default:
		parts = append(parts, "prices derived from the official reference")
	}
	return strings.Join(parts, ", ")
}

// cacheHitRate renders the hit rate with the window it was measured over and
// when it was computed. A hit rate without its window cannot be compared with
// another offer's.
func cacheHitRate(m *api.MarketplaceModel, w *render.Writer) string {
	if m.CacheHitRate <= 0 && m.CacheHitRateWindowSeconds <= 0 {
		return "-"
	}
	out := fmt.Sprintf("%.1f%%", m.CacheHitRate)
	if m.CacheHitRateWindowSeconds > 0 {
		out += " over " + spanString(int64(m.CacheHitRateWindowSeconds))
	}
	if m.CacheHitRateComputedAt > 0 {
		out += ", computed " + w.Time(m.CacheHitRateComputedAt)
	}
	return out
}

// spanString renders a number of seconds as a compact span: 30m, 1h30m, 7d.
func spanString(seconds int64) string {
	if seconds <= 0 {
		return "-"
	}
	days := seconds / 86400
	hours := (seconds % 86400) / 3600
	mins := (seconds % 3600) / 60
	secs := seconds % 60
	var b strings.Builder
	if days > 0 {
		fmt.Fprintf(&b, "%dd", days)
	}
	if hours > 0 {
		fmt.Fprintf(&b, "%dh", hours)
	}
	if mins > 0 && days == 0 {
		fmt.Fprintf(&b, "%dm", mins)
	}
	if secs > 0 && days == 0 && hours == 0 {
		fmt.Fprintf(&b, "%ds", secs)
	}
	if b.Len() == 0 {
		return "0s"
	}
	return b.String()
}

// availabilityFields renders the uptime numbers next to the reported
// availability. The probe-derived windows are only rendered when the platform
// reports them: an offer with no 7d buckets has nothing to say, and a row of
// dashes is noise rather than information.
func availabilityFields(m *api.MarketplaceModel) []render.Field {
	out := []render.Field{{Label: "Availability", Value: fmt.Sprintf("%.1f%% (reported)", m.Availability)}}
	if s := availabilitySummary(m.AvailabilityWindow); s != "" {
		out = append(out, render.Field{Label: "Availability (probes)", Value: s})
	}
	if s := availabilitySummary(m.Availability24h); s != "" {
		out = append(out, render.Field{Label: "Availability 24h", Value: s})
	}
	if s := availabilitySummary(m.Availability7d); s != "" {
		out = append(out, render.Field{Label: "Availability 7d", Value: s})
	}
	if s := availabilitySummary(m.AvailabilityRealtime); s != "" {
		out = append(out, render.Field{Label: "Availability realtime", Value: s})
	}
	return out
}

// availabilitySummary folds a list of availability buckets into the single rate
// they add up to, weighted by the probes behind each bucket, so that a quiet
// bucket cannot outweigh a busy one. It returns "" for a window the platform did
// not report.
func availabilitySummary(buckets []api.Availability) string {
	if len(buckets) == 0 {
		return ""
	}
	var successes, total int64
	first := buckets[0].BucketTime
	lastEnd := buckets[0].BucketTime + int64(buckets[0].BucketSeconds)
	for _, b := range buckets {
		successes += int64(b.Successes)
		total += int64(b.Total)
		if b.BucketTime < first {
			first = b.BucketTime
		}
		if end := b.BucketTime + int64(b.BucketSeconds); end > lastEnd {
			lastEnd = end
		}
	}
	var rate float64
	if total > 0 {
		rate = float64(successes) / float64(total) * 100
	} else {
		for _, b := range buckets {
			rate += b.Availability
		}
		rate /= float64(len(buckets))
	}
	out := fmt.Sprintf("%.1f%%", rate)
	if total > 0 {
		out += fmt.Sprintf(" (%d/%d probes)", successes, total)
	}
	out += fmt.Sprintf(" over %s in %d buckets", spanString(lastEnd-first), len(buckets))
	if buckets[0].BucketSeconds > 0 {
		out += " of " + spanString(int64(buckets[0].BucketSeconds))
	}
	return out
}

// probeFields renders the probe and authenticity scores, each with the sampling
// it rests on, plus one row per probe source when the platform sent detail.
func probeFields(m *api.MarketplaceModel, w *render.Writer) []render.Field {
	f := []render.Field{
		{Label: "Probe score", Value: probeScore(m)},
		{Label: "Authenticity score", Value: authenticityScore(m)},
	}
	return append(f, probeResultFields(m, w)...)
}

// probeScore renders the probe score with the number of probes it averages. A
// score without its sample count is misleading, so the count is never dropped:
// when the platform reports no count it says so instead of showing the score
// alone.
func probeScore(m *api.MarketplaceModel) string {
	if !m.ProbeScoreAvailable {
		return "not available"
	}
	source := "external probes"
	if m.ProbeScoreBuiltin {
		source = "built-in probes"
	}
	if m.ProbeScoreCount <= 0 {
		return fmt.Sprintf("%.1f, %s, count not reported", m.ProbeScore, source)
	}
	return fmt.Sprintf("%.1f from %d %s", m.ProbeScore, m.ProbeScoreCount, source)
}

// authenticityScore renders the platform's authenticity score.
func authenticityScore(m *api.MarketplaceModel) string {
	if !m.AuthenticityScoreAvailable {
		return "not available"
	}
	return fmt.Sprintf("%.2f", m.AuthenticityScore)
}

// probeResultFields renders the per-source probe records, one row per source so
// a model carrying several recordings stays readable.
func probeResultFields(m *api.MarketplaceModel, w *render.Writer) []render.Field {
	if len(m.ProbeResults) == 0 {
		return nil
	}
	out := make([]render.Field, 0, len(m.ProbeResults))
	for _, source := range render.SortedKeys(m.ProbeResults) {
		r := m.ProbeResults[source]
		parts := make([]string, 0, 8)
		if r.Status != "" {
			parts = append(parts, r.Status)
		}
		if r.Verdict != "" {
			parts = append(parts, "verdict "+r.Verdict)
		}
		if r.ScoreAvailable {
			parts = append(parts, fmt.Sprintf("score %.1f", r.Score))
		}
		if r.DetectedModel != "" {
			parts = append(parts, "detected "+r.DetectedModel)
		}
		if r.ModelReplacementRisk {
			parts = append(parts, "model replacement risk")
		}
		if r.EnhancedRecheckRequired {
			parts = append(parts, "recheck required")
		}
		if r.LatencyMs > 0 {
			parts = append(parts, fmt.Sprintf("%d ms", r.LatencyMs))
		}
		switch {
		case r.Error != "":
			parts = append(parts, "error: "+r.Error)
		case r.Diagnostic != "":
			parts = append(parts, "diagnostic: "+r.Diagnostic)
		}
		if t := w.Time(r.UpdatedTime); t != "-" {
			parts = append(parts, "last "+t)
		} else if t := w.Time(r.CreatedTime); t != "-" {
			parts = append(parts, "at "+t)
		}
		if len(parts) == 0 {
			parts = append(parts, "-")
		}
		out = append(out, render.Field{Label: "Probe " + source, Value: strings.Join(parts, ", ")})
	}
	return out
}

// riskLine renders the platform's risk summary; it is what explains why an
// offer can disappear from the listing without warning.
func riskLine(m *api.MarketplaceModel, w *render.Writer) string {
	r := m.RiskSummary
	if r.RiskLevel == "" && r.ObservedCount == 0 && r.ErrorCount == 0 {
		return "none reported"
	}
	level := r.RiskLevel
	if level == "" {
		level = "unrated"
	}
	parts := []string{level}
	if r.WindowMinutes > 0 {
		parts = append(parts, "over a "+spanString(int64(r.WindowMinutes)*60)+" window")
	}
	switch {
	case r.ObservedCount > 0:
		parts = append(parts, fmt.Sprintf("%.2f%% errors (%d/%d observed)", r.ErrorRate*100, r.ErrorCount, r.ObservedCount))
	case r.ErrorCount > 0:
		parts = append(parts, fmt.Sprintf("%d errors", r.ErrorCount))
	}
	if r.EvaluatedWindowCount > 0 {
		parts = append(parts, fmt.Sprintf("%d of %d windows bad", r.BadWindowCount, r.EvaluatedWindowCount))
	}
	if r.LatestErrorAt > 0 {
		last := "last error " + w.Time(r.LatestErrorAt)
		var detail []string
		if r.HTTPCode > 0 {
			detail = append(detail, fmt.Sprintf("http %d", r.HTTPCode))
		}
		if r.ErrorType != "" {
			detail = append(detail, r.ErrorType)
		}
		if r.ErrorCode != "" {
			detail = append(detail, r.ErrorCode)
		}
		if len(detail) > 0 {
			last += " (" + strings.Join(detail, ", ") + ")"
		}
		parts = append(parts, last)
	}
	return strings.Join(parts, ", ")
}

// listingLocks renders the flags that freeze an offer's listing, which is why a
// model may stay up at a price the platform would otherwise have changed.
func listingLocks(m *api.MarketplaceModel) string {
	var parts []string
	if m.AutoDelistLocked {
		parts = append(parts, "auto-delist locked by the platform")
	}
	if m.IsOfficialLocked {
		parts = append(parts, "official flag locked")
	}
	if len(parts) == 0 {
		return "none"
	}
	return strings.Join(parts, ", ")
}

// traffic renders the request count with the token volume behind it.
func traffic(m *api.MarketplaceModel) string {
	out := strconv.FormatInt(m.TotalRequests, 10) + " requests"
	if m.TotalTokens > 0 {
		out += ", " + compactCount(m.TotalTokens) + " tokens"
	}
	return out
}

// compactCount renders a large count with a unit suffix.
func compactCount(n int64) string {
	switch {
	case n >= 1_000_000_000:
		return fmt.Sprintf("%.1fB", float64(n)/1e9)
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1_000:
		return fmt.Sprintf("%.1fK", float64(n)/1e3)
	}
	return strconv.FormatInt(n, 10)
}

// pendingPriceFields renders the price contract the platform has staged but not
// yet made authoritative. It is empty for most offers, and then it renders
// nothing at all rather than a row of zeroes.
func pendingPriceFields(m *api.MarketplaceModel, w *render.Writer) []render.Field {
	hasPrice := m.PendingPriceContractVersion > 0 || m.PendingInputPrice > 0 ||
		m.PendingOutputPrice > 0 || m.PendingFixedPrice > 0 || m.PendingBillingMode != ""
	hasCache := m.PendingCacheReadPrice > 0 || m.PendingCacheCreationPrice > 0 ||
		m.PendingCacheCreationPrice1h > 0 || m.PendingCachePricingAuthoritative
	if !hasPrice && !hasCache {
		return nil
	}
	ccy := m.PendingPriceCurrency
	out := make([]render.Field, 0, 3)
	if hasPrice {
		parts := []string{
			fmt.Sprintf("contract v%d", m.PendingPriceContractVersion),
			"in " + priceUnit(m.PendingInputPrice, ccy),
			"out " + priceUnit(m.PendingOutputPrice, ccy),
		}
		if m.PendingFixedPrice > 0 {
			parts = append(parts, "fixed "+priceUnit(m.PendingFixedPrice, ccy))
		}
		if m.PendingBillingMode != "" {
			parts = append(parts, "billing "+m.PendingBillingMode)
		}
		if m.PendingPricingStrategy != "" {
			parts = append(parts, "strategy "+m.PendingPricingStrategy)
		}
		out = append(out, render.Field{Label: "Pending price", Value: strings.Join(parts, ", ")})

		state := []string{fmt.Sprintf("review status %d", m.PendingPriceReviewStatus)}
		if m.PendingPriceRequestedAt > 0 {
			state = append(state, "requested "+w.Time(m.PendingPriceRequestedAt))
		}
		if m.PendingPriceEffectiveAt > 0 {
			state = append(state, "effective "+w.Time(m.PendingPriceEffectiveAt))
		} else {
			state = append(state, "no effective time set")
		}
		out = append(out, render.Field{Label: "Pending price state", Value: strings.Join(state, ", ")})
	}
	if hasCache {
		authority := "cache pricing not authoritative"
		if m.PendingCachePricingAuthoritative {
			authority = "cache pricing authoritative"
		}
		parts := []string{
			authority,
			"read " + priceUnit(m.PendingCacheReadPrice, ccy),
			"creation " + priceUnit(m.PendingCacheCreationPrice, ccy),
			"creation 1h " + priceUnit(m.PendingCacheCreationPrice1h, ccy),
		}
		if m.PendingEffectiveCacheReadPrice > 0 && m.PendingEffectiveCacheReadPrice != m.PendingCacheReadPrice {
			parts = append(parts, "effective read "+priceUnit(m.PendingEffectiveCacheReadPrice, ccy))
		}
		if m.PendingEffectiveCacheCreationPrice > 0 && m.PendingEffectiveCacheCreationPrice != m.PendingCacheCreationPrice {
			parts = append(parts, "effective creation "+priceUnit(m.PendingEffectiveCacheCreationPrice, ccy))
		}
		if m.PendingEffectiveCacheCreationPrice1h > 0 && m.PendingEffectiveCacheCreationPrice1h != m.PendingCacheCreationPrice1h {
			parts = append(parts, "effective creation 1h "+priceUnit(m.PendingEffectiveCacheCreationPrice1h, ccy))
		}
		out = append(out, render.Field{Label: "Pending cache price", Value: strings.Join(parts, ", ")})
	}
	return out
}

// cacheReadCell renders the cache-read price per 1M tokens in the row's
// currency, so two offers of the same model can be compared on what a cached
// prompt costs rather than only on the headline input price.
//
// An offer with no cache-read price shows a dash: that is not a price of zero.
func cacheReadCell(m api.MarketplaceModel) string {
	price := m.EffectiveCacheReadPrice
	if price <= 0 {
		price = m.CacheReadPrice
	}
	if price <= 0 {
		return "-"
	}
	return fmt.Sprintf("%.4f", price)
}

// probeCell renders the probe score with the number of probes behind it, in the
// same slash form the TPS column uses for its samples. A score on its own says
// nothing about how much testing stands behind it.
func probeCell(m api.MarketplaceModel) string {
	if !m.ProbeScoreAvailable {
		return "-"
	}
	return fmt.Sprintf("%.1f/%d", m.ProbeScore, m.ProbeScoreCount)
}
