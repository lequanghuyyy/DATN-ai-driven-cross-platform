// Command allocsim runs the EX-ALLOC experiment of docs/ai/allocation/PROTOCOL.md and writes its results.
//
//	go run ./cmd/allocsim -seeds 30 -protocol ../../docs/ai/allocation/PROTOCOL.md \
//	    -out ../../docs/ai/allocation/results/allocsim.json -md ../../docs/ai/allocation/RESULTS.md
//	go run ./cmd/allocsim -experiment 3 -protocol ../../docs/ai/allocation/PROTOCOL_3.md \
//	    -out ../../docs/ai/allocation/results/allocsim3.json -md ../../docs/ai/allocation/RESULTS_3.md
//	go run ./cmd/allocsim -experiment 2 -protocol ../../docs/ai/allocation/PROTOCOL_2.md \
//	    -out ../../docs/ai/allocation/results/allocsim2.json -md ../../docs/ai/allocation/RESULTS_2.md
//
// Every cell, every policy and every seed is reported, including the ones that go against the hypotheses.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/ai/allocsim"
)

type output struct {
	Experiment   int                   `json:"experiment"`
	Protocol     string                `json:"protocol"`
	ProtocolSHA  string                `json:"protocol_sha256"`
	ConfigSHA    string                `json:"config_sha256"`
	GoVersion    string                `json:"go_version"`
	GeneratedAt  string                `json:"generated_at"`
	Seeds        int                   `json:"seeds"`
	Params       allocsim.Params       `json:"params"`
	Cells        []allocsim.CellResult `json:"cells"`
	Hypotheses   []hypothesis          `json:"hypotheses"`
	StockByLabel map[string]int        `json:"stock_by_label"`
}

type hypothesis struct {
	ID        string   `json:"id"`
	Claim     string   `json:"claim"`
	Checked   int      `json:"cells_checked"`
	Matched   int      `json:"cells_matching_prediction"`
	Mismatch  []string `json:"mismatches"`
	Supported bool     `json:"supported"`
}

func main() {
	experiment := flag.Int("experiment", 1, "1 = EX-ALLOC (seeds 1-30), 2 = EX-ALLOC-2 (seeds 101-130), 3 = EX-ALLOC-3 shared stock (seeds 201-230)")
	seedCount := flag.Int("seeds", 30, "number of seeds (the protocols fix 30)")
	protocolPath := flag.String("protocol", "", "path of PROTOCOL.md, hashed into the output")
	outPath := flag.String("out", "", "JSON output path")
	mdPath := flag.String("md", "", "Markdown report path")
	flag.Parse()

	params := allocsim.DefaultParams()
	seeds, policies := allocsim.Seeds(*seedCount), allocsim.Policies
	if *experiment == 2 {
		seeds, policies = allocsim.SeedsFrom(101, *seedCount), allocsim.PoliciesTwo
	} else if *experiment == 3 {
		seeds, policies = allocsim.SeedsFrom(201, *seedCount), allocsim.PoliciesThree
	} else if *experiment != 1 {
		fatal(fmt.Errorf("unknown experiment %d", *experiment))
	}
	cells := allocsim.Cells()
	poolCells := allocsim.PoolCells()
	if *experiment == 3 {
		cells = nil
	}

	n := len(cells)
	if *experiment == 3 {
		n = len(poolCells)
	}
	results := make([]allocsim.CellResult, n)
	var wg sync.WaitGroup
	sem := make(chan struct{}, runtime.NumCPU())
	for i := 0; i < n; i++ {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int) {
			defer wg.Done()
			defer func() { <-sem }()
			if *experiment == 3 {
				results[i] = allocsim.EvaluatePool(poolCells[i], params, seeds, policies)
			} else {
				results[i] = allocsim.Evaluate(cells[i], params, seeds, policies)
			}
		}(i)
	}
	wg.Wait()

	stock := map[string]int{}
	for _, c := range cells {
		stock[c.StockName] = c.StockUnits
	}
	configJSON, _ := json.Marshal(map[string]any{"experiment": *experiment, "first_seed": seeds[0], "policies": policies, "params": params, "seeds": *seedCount, "stock": stock, "scenarios": allocsim.Scenarios(), "latencies": allocsim.Latencies()})
	out := output{Experiment: *experiment, Protocol: *protocolPath, ConfigSHA: sum(configJSON), GoVersion: runtime.Version(), GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		Seeds: *seedCount, Params: params, Cells: results, StockByLabel: stock}
	if *protocolPath != "" {
		raw, err := os.ReadFile(*protocolPath)
		if err != nil {
			fatal(err)
		}
		out.ProtocolSHA = sum(normalizeNewlines(raw))
	}
	switch *experiment {
	case 2:
		out.Hypotheses = evaluateHypothesesTwo(results)
	case 3:
		out.Hypotheses = evaluateHypothesesThree(results)
	default:
		out.Hypotheses = evaluateHypotheses(results)
	}

	if *outPath != "" {
		encoded, _ := json.MarshalIndent(out, "", "  ")
		write(*outPath, append(encoded, '\n'))
	}
	report := markdown(out)
	if *experiment == 3 {
		report = markdownThree(out)
	}
	if *mdPath != "" {
		write(*mdPath, []byte(report))
	}
	for _, h := range out.Hypotheses {
		fmt.Printf("%s supported=%v (%d/%d cells match the prediction)\n", h.ID, h.Supported, h.Matched, h.Checked)
	}
}

func normalizeNewlines(b []byte) []byte { return []byte(strings.ReplaceAll(string(b), "\r\n", "\n")) }

func sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func write(path string, data []byte) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		fatal(err)
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "allocsim:", err)
	os.Exit(1)
}

func find(cell allocsim.CellResult, policy allocsim.Policy) allocsim.PolicyResult {
	for _, p := range cell.Policies {
		if p.Policy == policy {
			return p
		}
	}
	panic("policy missing")
}

// evaluateHypotheses applies the protocol's section 6 rules mechanically.
//
//	H1: recent_share beats equal on net value (r=3) in skewed, shift, skewed_live with tight stock; ties in balanced.
//	H2: forecast_risk oversells less than recent_share in medium and slow_one; ties in fast.
//	H3: forecast_risk beats recent_share on net value (r=3) in slow_one; does not beat it in fast.
func evaluateHypotheses(cells []allocsim.CellResult) []hypothesis {
	h1 := hypothesis{ID: "H1", Claim: "recent_share thắng equal (giá trị ròng, r=3) ở skewed/shift/skewed_live khi tồn sát; hoà ở balanced"}
	h2 := hypothesis{ID: "H2", Claim: "forecast_risk bán vượt tồn ít hơn recent_share ở medium và slow_one; hoà ở fast"}
	h3 := hypothesis{ID: "H3", Claim: "forecast_risk thắng recent_share (giá trị ròng, r=3) ở slow_one; không thắng ở fast"}
	for _, cell := range cells {
		name := fmt.Sprintf("%s/%s/%s", cell.Scenario, cell.Stock, cell.Latency)
		if cell.Stock == "tight" {
			verdict := find(cell, allocsim.RecentShare).Against[allocsim.Equal].Net3.Verdict
			want := allocsim.Win
			if cell.Scenario == "balanced" {
				want = allocsim.Tie
			}
			check(&h1, name, string(verdict), string(want), verdict == want)
		}
		over := find(cell, allocsim.ForecastRisk).Against[allocsim.RecentShare].Oversold
		fewer := over.High < 0
		switch cell.Latency {
		case "medium", "slow_one":
			check(&h2, name, oversoldLabel(over), "fewer", fewer)
		default:
			check(&h2, name, oversoldLabel(over), "same", over.Low <= 0 && over.High >= 0)
		}
		net := find(cell, allocsim.ForecastRisk).Against[allocsim.RecentShare].Net3.Verdict
		switch cell.Latency {
		case "slow_one":
			check(&h3, name, string(net), "win", net == allocsim.Win)
		case "fast":
			check(&h3, name, string(net), "not win", net != allocsim.Win)
		}
	}
	hs := []hypothesis{h1, h2, h3}
	for i := range hs {
		hs[i].Supported = hs[i].Checked > 0 && hs[i].Matched == hs[i].Checked
	}
	return hs
}

// evaluateHypothesesTwo applies section 3 of PROTOCOL_2.md mechanically.
//
//	H4: recency_weighted never loses to recent_share, and beats it in shift with tight stock.
//	H5: recency_weighted beats equal in skewed, shift, skewed_live with tight stock; ties in balanced.
//	H6: recency_weighted oversells no differently from equal in every cell.
func evaluateHypothesesTwo(cells []allocsim.CellResult) []hypothesis {
	h4 := hypothesis{ID: "H4", Claim: "recency_weighted không thua recent_share ở ô nào, và thắng ở shift/tồn sát"}
	h5 := hypothesis{ID: "H5", Claim: "recency_weighted thắng equal (giá trị ròng, r=3) ở skewed/shift/skewed_live khi tồn sát; hoà ở balanced"}
	h6 := hypothesis{ID: "H6", Claim: "bán vượt tồn của recency_weighted không khác equal ở mọi ô"}
	for _, cell := range cells {
		name := fmt.Sprintf("%s/%s/%s", cell.Scenario, cell.Stock, cell.Latency)
		rw := find(cell, allocsim.RecencyWeighted)
		vsShare := rw.Against[allocsim.RecentShare].Net3.Verdict
		check(&h4, name+" (không thua)", string(vsShare), "win or tie", vsShare != allocsim.Loss)
		if cell.Scenario == "shift" && cell.Stock == "tight" {
			check(&h4, name+" (thắng)", string(vsShare), "win", vsShare == allocsim.Win)
		}
		if cell.Stock == "tight" {
			vsEqual := rw.Against[allocsim.Equal].Net3.Verdict
			want := allocsim.Win
			if cell.Scenario == "balanced" {
				want = allocsim.Tie
			}
			check(&h5, name, string(vsEqual), string(want), vsEqual == want)
		}
		over := rw.Against[allocsim.Equal].Oversold
		check(&h6, name, oversoldLabel(over), "same", over.Low <= 0 && over.High >= 0)
	}
	hs := []hypothesis{h4, h5, h6}
	for i := range hs {
		hs[i].Supported = hs[i].Checked > 0 && hs[i].Matched == hs[i].Checked
	}
	return hs
}

// evaluateHypothesesThree applies section 6 of PROTOCOL_3.md mechanically.
//
//	H7:  at 60 units/day ai_cap ties pool on net value r=3 (9 cells).
//	H8:  at 6000/day with medium and slow_one latency, pool oversells (mean oversold interval above 0) (6 cells).
//	H9:  in those cells ai_cap oversells less than pool AND beats it on net value r=25.
//	H10: in those cells ai_cap does not lose to global_buffer on net value r=25.
//	H11: at 6000/day with fast latency ai_cap ties pool on net value r=3 (3 cells).
func evaluateHypothesesThree(cells []allocsim.CellResult) []hypothesis {
	h7 := hypothesis{ID: "H7", Claim: "ở 60 đơn vị/ngày, ai_cap hoà pool về giá trị ròng r=3"}
	h8 := hypothesis{ID: "H8", Claim: "ở 6000/ngày với độ trễ medium và slow_one, pool có bán nhầm"}
	h9 := hypothesis{ID: "H9", Claim: "ở các ô đó, ai_cap bán nhầm ít hơn pool và thắng về giá trị ròng r=25"}
	h10 := hypothesis{ID: "H10", Claim: "ở các ô đó, ai_cap không thua global_buffer về giá trị ròng r=25"}
	h11 := hypothesis{ID: "H11", Claim: "ở 6000/ngày với độ trễ fast, ai_cap hoà pool về giá trị ròng r=3"}
	for _, cell := range cells {
		name := fmt.Sprintf("%s/%s/%s", cell.Scenario, cell.Stock, cell.Latency)
		pool, capped := find(cell, allocsim.PoolOpen), find(cell, allocsim.PoolAICap)
		vsPool := capped.Against[allocsim.PoolOpen]
		slow := cell.Latency == "medium" || cell.Latency == "slow_one"
		switch {
		case cell.Stock == "60/ngày":
			check(&h7, name, string(vsPool.Net3.Verdict), "tie", vsPool.Net3.Verdict == allocsim.Tie)
		case cell.Stock == "6000/ngày" && slow:
			check(&h8, name, fmt.Sprintf("oversold %s", iv(pool.Oversold, 2)), "above 0", pool.Oversold.Low > 0)
			check(&h9, name+" (bán nhầm)", oversoldLabel(vsPool.Oversold), "fewer", vsPool.Oversold.High < 0)
			check(&h9, name+" (ròng r=25)", string(vsPool.Net25.Verdict), "win", vsPool.Net25.Verdict == allocsim.Win)
			vsGlobal := capped.Against[allocsim.PoolGlobalBuffer].Net25.Verdict
			check(&h10, name, string(vsGlobal), "win or tie", vsGlobal != allocsim.Loss)
		case cell.Stock == "6000/ngày" && cell.Latency == "fast":
			check(&h11, name, string(vsPool.Net3.Verdict), "tie", vsPool.Net3.Verdict == allocsim.Tie)
		}
	}
	hs := []hypothesis{h7, h8, h9, h10, h11}
	for i := range hs {
		hs[i].Supported = hs[i].Checked > 0 && hs[i].Matched == hs[i].Checked
	}
	return hs
}

func markdownThree(o output) string {
	var b strings.Builder
	b.WriteString("# Kết quả EX-ALLOC-3: kho dùng chung\n\n")
	fmt.Fprintf(&b, "Sinh tự động bởi `apps/api/cmd/allocsim`; **không sửa tay**. Giao thức: `%s` (sha256 `%s`). Cấu hình sha256 `%s`. %d seed, %d ô, %s.\n\n",
		filepath.Base(o.Protocol), short(o.ProtocolSHA), short(o.ConfigSHA), o.Seeds, len(o.Cells), o.GoVersion)
	b.WriteString("Số trong ngoặc vuông là khoảng tin cậy 95% (phân phối t, ghép cặp theo seed). Thắng/thua/hoà theo quy tắc của giao thức. Bán nhầm là số đơn vị kênh bán khi kho thật đã hết.\n\n")
	b.WriteString("## Giả thuyết\n\n| | Dự đoán | Số kiểm tra khớp | Kết luận |\n|---|---|---|---|\n")
	for _, h := range o.Hypotheses {
		verdict := "**không được ủng hộ đầy đủ**"
		if h.Supported {
			verdict = "được ủng hộ"
		}
		fmt.Fprintf(&b, "| %s | %s | %d/%d | %s |\n", h.ID, h.Claim, h.Matched, h.Checked, verdict)
	}
	b.WriteString("\nCác kiểm tra đi ngược dự đoán:\n\n")
	none := true
	for _, h := range o.Hypotheses {
		for _, m := range h.Mismatch {
			fmt.Fprintf(&b, "- %s · %s\n", h.ID, m)
			none = false
		}
	}
	if none {
		b.WriteString("- (không có)\n")
	}
	b.WriteString("\n## Toàn bộ các ô\n\nCột: số bán, bán nhầm, mất đơn khi kho còn hàng, tồn dư cuối kỳ, giá trị ròng r=3 và r=25. Hai cột cuối so với `pool` và với `global_buffer` theo giá trị ròng r=3 (hiệu trung bình trong ngoặc).\n\n")
	for _, c := range o.Cells {
		fmt.Fprintf(&b, "### %s · lưu lượng %s · độ trễ %s\n\n", c.Scenario, c.Stock, c.Latency)
		b.WriteString("| Nhánh | Bán | Bán nhầm | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với pool | So với global_buffer |\n|---|---|---|---|---|---|---|---|---|\n")
		for _, p := range c.Policies {
			vsPool, vsGlobal := "–", "–"
			if p.Policy != allocsim.PoolOpen {
				cmp := p.Against[allocsim.PoolOpen]
				vsPool = fmt.Sprintf("%s (%+.1f)", mark(cmp.Net3.Verdict), cmp.Net3.Mean)
			}
			if p.Policy != allocsim.PoolOpen && p.Policy != allocsim.PoolGlobalBuffer {
				cmp := p.Against[allocsim.PoolGlobalBuffer]
				vsGlobal = fmt.Sprintf("%s (%+.1f)", mark(cmp.Net3.Verdict), cmp.Net3.Mean)
			}
			fmt.Fprintf(&b, "| %s | %.0f | %s | %.1f | %.0f | %s | %.0f | %s | %s |\n", p.Policy, p.Sold.Mean, iv(p.Oversold, 2), p.LostWithStock.Mean, p.Idle.Mean, iv(p.Net3, 1), p.Net25.Mean, vsPool, vsGlobal)
		}
		b.WriteString("\n")
	}
	b.WriteString("## Giới hạn\n\nXem mục 8 của giao thức: mô phỏng, nhu cầu Poisson độc lập, độ trễ đo hoàn hảo, mỗi lần đồng bộ là một mẫu độc lập, lưu lượng 6000/ngày là giả định để tìm điểm bắt đầu có lợi.\n")
	return b.String()
}

func check(h *hypothesis, cell, got, want string, ok bool) {
	h.Checked++
	if ok {
		h.Matched++
		return
	}
	h.Mismatch = append(h.Mismatch, fmt.Sprintf("%s: got %s, predicted %s", cell, got, want))
}

func oversoldLabel(d allocsim.Diff) string {
	switch {
	case d.High < 0:
		return "fewer"
	case d.Low > 0:
		return "more"
	default:
		return "same"
	}
}

func mark(v allocsim.Verdict) string {
	switch v {
	case allocsim.Win:
		return "thắng"
	case allocsim.Loss:
		return "thua"
	}
	return "hoà"
}

func iv(i allocsim.Interval, digits int) string {
	return fmt.Sprintf("%.*f [%.*f; %.*f]", digits, i.Mean, digits, i.Low, digits, i.High)
}

func markdown(o output) string {
	var b strings.Builder
	title := "EX-ALLOC"
	if o.Experiment == 2 {
		title = "EX-ALLOC-2"
	}
	fmt.Fprintf(&b, "# Kết quả %s\n\n", title)
	fmt.Fprintf(&b, "Sinh tự động bởi `apps/api/cmd/allocsim`; **không sửa tay**. Giao thức: `%s` (sha256 `%s`). Cấu hình sha256 `%s`. %d seed, %d ô, %s.\n\n",
		filepath.Base(o.Protocol), short(o.ProtocolSHA), short(o.ConfigSHA), o.Seeds, len(o.Cells), o.GoVersion)
	fmt.Fprintf(&b, "Số trong ngoặc vuông là khoảng tin cậy 95%% (phân phối t, ghép cặp theo seed cho các phép so sánh). \"Thắng/thua/hoà\" theo quy tắc của giao thức: thắng khi hiệu trung bình của giá trị ròng (r=3) dương và khoảng tin cậy loại trừ 0.\n\n")
	fmt.Fprintf(&b, "Tồn ban đầu: sát = %d, dư = %d. Nhu cầu kỳ vọng 14 ngày = 840.\n\n", o.StockByLabel["tight"], o.StockByLabel["ample"])

	b.WriteString("## Giả thuyết\n\n| | Dự đoán | Số ô khớp dự đoán | Kết luận |\n|---|---|---|---|\n")
	for _, h := range o.Hypotheses {
		verdict := "**không được ủng hộ đầy đủ**"
		if h.Supported {
			verdict = "được ủng hộ"
		}
		fmt.Fprintf(&b, "| %s | %s | %d/%d | %s |\n", h.ID, h.Claim, h.Matched, h.Checked, verdict)
	}
	b.WriteString("\nCác ô đi ngược dự đoán:\n\n")
	any := false
	for _, h := range o.Hypotheses {
		for _, m := range h.Mismatch {
			fmt.Fprintf(&b, "- %s · %s\n", h.ID, m)
			any = true
		}
	}
	if !any {
		b.WriteString("- (không có)\n")
	}

	b.WriteString("\n## Toàn bộ các ô\n\n")
	b.WriteString("Cột: số bán, bán vượt tồn, mất đơn khi kho còn hàng, tồn dư cuối kỳ, giá trị ròng r=3 (và r=25). Hai cột cuối so với `equal` và với `recent_share` theo giá trị ròng r=3 (hiệu trung bình trong ngoặc).\n\n")
	for _, c := range o.Cells {
		fmt.Fprintf(&b, "### %s · tồn %s · độ trễ %s\n\n", c.Scenario, c.Stock, c.Latency)
		b.WriteString("| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |\n|---|---|---|---|---|---|---|---|---|\n")
		for _, p := range c.Policies {
			vsEqual, vsShare := "–", "–"
			if p.Policy != allocsim.Equal {
				cmp := p.Against[allocsim.Equal]
				vsEqual = fmt.Sprintf("%s (%+.1f)", mark(cmp.Net3.Verdict), cmp.Net3.Mean)
			}
			if p.Policy != allocsim.Equal && p.Policy != allocsim.RecentShare {
				cmp := p.Against[allocsim.RecentShare]
				vsShare = fmt.Sprintf("%s (%+.1f)", mark(cmp.Net3.Verdict), cmp.Net3.Mean)
			}
			fmt.Fprintf(&b, "| %s | %.0f | %.1f | %.1f | %.0f | %s | %.0f | %s | %s |\n", p.Policy, p.Sold.Mean, p.Oversold.Mean, p.LostWithStock.Mean, p.Idle.Mean,
				iv(p.Net3, 1), p.Net25.Mean, vsEqual, vsShare)
		}
		b.WriteString("\n")
	}
	b.WriteString("## Giới hạn\n\nXem mục 7 của giao thức. Đây là mô phỏng với nhu cầu Poisson độc lập, độ trễ đo hoàn hảo và dự báo là tổng 7 ngày gần nhất; chưa có kết quả nào từ doanh số thật.\n")
	return b.String()
}

func short(hash string) string {
	if len(hash) > 12 {
		return hash[:12]
	}
	return hash
}
