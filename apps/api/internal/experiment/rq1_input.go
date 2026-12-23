package experiment

import (
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"strconv"
)

const rqDays = 14

type hmRow struct {
	id     string
	hist   [2]int
	orders [rqDays][2]int
}

func readHM(path string) ([]hmRow, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := csv.NewReader(f)
	header, e := r.Read()
	if e != nil || len(header) != 31 || header[0] != "article_id" || header[1] != "h1" || header[2] != "h2" {
		return nil, fmt.Errorf("invalid H&M header")
	}
	for i := 0; i < 28; i++ {
		if header[3+i] != fmt.Sprintf("d%d_c%d", i/2, i%2+1) {
			return nil, fmt.Errorf("unexpected day/channel ordering")
		}
	}
	var rows []hmRow
	used := map[string]bool{}
	for {
		rec, e := r.Read()
		if e == io.EOF {
			break
		}
		if e != nil {
			return nil, e
		}
		id, e := strconv.ParseUint(rec[0], 10, 32)
		if e != nil || id == 0 || used[rec[0]] || strconv.FormatUint(id, 10) != rec[0] {
			return nil, fmt.Errorf("bad or duplicate article at row %d", len(rows)+2)
		}
		used[rec[0]] = true
		row := hmRow{id: rec[0]}
		for i, s := range rec[1:] {
			v, e := strconv.Atoi(s)
			if e != nil || v < 0 || v > 1000000 || (i < 2 && v == 0) {
				return nil, fmt.Errorf("invalid count row %d", len(rows)+2)
			}
			if i < 2 {
				row.hist[i] = v
			} else {
				row.orders[(i-2)/2][i%2] = v
			}
		}
		rows = append(rows, row)
	}
	if len(rows) != 10000 {
		return nil, fmt.Errorf("expected 10000 H&M variants, got %d", len(rows))
	}
	return rows, nil
}
