package world

import (
	"encoding/base64"
	"fmt"
	"strings"
)

// maxCells is how many cells one table may take up on screen. Bigger tables put
// several rows into one cell.
const maxCells = 1800

// Slab is one table as a field of cells, in row order.
type Slab struct {
	Name    string `json:"name"`
	Rows    int    `json:"rows"`
	Cells   int    `json:"cells"`
	Per     int    `json:"per"`               // rows per cell
	Heights string `json:"heights,omitempty"` // one byte per cell, base64, from the first money-like column
	Measure string `json:"measure,omitempty"`
}

func perCell(rows int) int { return max(1, (rows+maxCells-1)/maxCells) }

var measures = []string{"total", "amount", "balance", "price", "order_total"}

// Field describes every table that holds rows.
func (w *World) Field() []Slab {
	out := []Slab{}
	t, err := w.read("select name from sqlite_master where type='table' and name not like 'sqlite_%' order by name", 100)
	if err != nil {
		return out
	}
	for _, r := range t.Rows {
		name := fmt.Sprint(r[0])
		q := `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
		rows := int(w.NumberOr(0, "select count(*) from "+q))
		if rows == 0 {
			continue
		}
		s := Slab{Name: name, Rows: rows, Per: perCell(rows)}
		s.Cells = (rows + s.Per - 1) / s.Per
		for _, m := range measures {
			v, err := w.read(`select "`+m+`" from `+q, scanCap)
			// SQLite reads an unknown quoted name as text, so check for numbers.
			if err != nil || len(v.Rows) == 0 {
				continue
			}
			if _, ok := num(v.Rows[0][0]); !ok {
				continue
			}
			sum, top := make([]float64, s.Cells), 0.0
			for i, x := range v.Rows {
				if f, ok := num(x[0]); ok && i/s.Per < s.Cells {
					sum[i/s.Per] += f
					top = max(top, sum[i/s.Per])
				}
			}
			if top > 0 {
				b := make([]byte, s.Cells)
				for i, f := range sum {
					b[i] = byte(max(0, f) / top * 255)
				}
				s.Heights, s.Measure = base64.StdEncoding.EncodeToString(b), m
			}
			break
		}
		out = append(out, s)
	}
	return out
}

func num(v any) (float64, bool) {
	switch x := v.(type) {
	case int64:
		return float64(x), true
	case float64:
		return x, true
	}
	return 0, false
}

// Row reads one row of a table by its position in the field.
func (w *World) Row(table string, i int) (*Table, error) {
	for _, s := range w.Field() {
		if s.Name == table && i >= 0 && i < s.Rows {
			return w.read(`select * from "`+strings.ReplaceAll(table, `"`, `""`)+`" limit 1 offset ?`, 1, i)
		}
	}
	return nil, fmt.Errorf("there is no such row")
}

// maskOf marks the cells that hold any of the given row positions.
func maskOf(rows int, hit []int) string {
	per := perCell(rows)
	b := make([]byte, ((rows+per-1)/per+7)/8)
	for _, i := range hit {
		c := i / per
		b[c/8] |= 1 << (c % 8)
	}
	return base64.StdEncoding.EncodeToString(b)
}
