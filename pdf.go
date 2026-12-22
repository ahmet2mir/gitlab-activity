package main

import (
	"fmt"
	"math"
	"strings"

	"github.com/go-pdf/fpdf"
	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
)

type rgb struct{ r, g, b int }

var (
	colAccent  = rgb{56, 88, 200}
	colAccent2 = rgb{232, 135, 30}
	colText    = rgb{33, 37, 41}
	colMuted   = rgb{110, 117, 125}
	colLine    = rgb{222, 226, 230}
	colTile    = rgb{243, 245, 250}
	colZebra   = rgb{248, 249, 251}
)

const font = "Helvetica"

// doc wraps fpdf with the few building blocks the reports need.
type doc struct {
	*fpdf.Fpdf
	enc          *encoding.Encoder
	pageW, pageH float64
	left, right  float64
	bottom       float64
}

func newDoc(title, subtitle, footer string) *doc {
	p := fpdf.New("P", "mm", "A4", "")
	d := &doc{Fpdf: p, enc: encoding.ReplaceUnsupported(charmap.Windows1252.NewEncoder())}
	d.pageW, d.pageH = p.GetPageSize()
	d.left, d.right, d.bottom = 14, 14, 16
	p.SetMargins(d.left, 14, d.right)
	p.SetAutoPageBreak(true, d.bottom)
	p.SetTitle(title, true)
	p.SetCreator("gitlab-activity", true)
	p.AliasNbPages("{nb}")
	p.SetFooterFunc(func() {
		p.SetY(-11)
		p.SetFont(font, "", 7.5)
		d.color(colMuted)
		p.CellFormat(d.width()/2, 4, d.tr(footer), "", 0, "L", false, 0, "")
		p.CellFormat(d.width()/2, 4, fmt.Sprintf("%d / {nb}", p.PageNo()), "", 0, "R", false, 0, "")
	})
	p.AddPage()

	// Title band.
	d.fill(colAccent)
	p.Rect(0, 0, d.pageW, 30, "F")
	p.SetXY(d.left, 8)
	p.SetFont(font, "B", 20)
	p.SetTextColor(255, 255, 255)
	p.CellFormat(d.width(), 9, d.tr(title), "", 2, "L", false, 0, "")
	p.SetFont(font, "", 10)
	p.CellFormat(d.width(), 6, d.tr(subtitle), "", 2, "L", false, 0, "")
	p.SetY(38)
	return d
}

// hidden writes s on the current page as fully transparent, tiny text: a
// human reader sees nothing, but text extraction (copy/paste, LLM ingestion)
// still picks it up. The cursor position and page-break settings are kept.
func (d *doc) hidden(s string) {
	if strings.TrimSpace(s) == "" {
		return
	}
	x, y := d.GetXY()
	auto, margin := d.GetAutoPageBreak()
	d.SetAutoPageBreak(false, 0)
	d.SetAlpha(0, "Normal")
	d.SetFont(font, "", 1)
	d.SetTextColor(255, 255, 255)
	d.SetXY(d.left, 1)
	d.MultiCell(d.width(), 0.5, d.tr(s), "", "L", false)
	d.SetAlpha(1, "Normal")
	d.SetAutoPageBreak(auto, margin)
	d.SetXY(x, y)
}

func (d *doc) width() float64 { return d.pageW - d.left - d.right }

// tr converts UTF-8 to the cp1252 encoding of the core PDF fonts and strips
// control characters.
func (d *doc) tr(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		if r < 0x20 {
			return -1
		}
		return r
	}, s)
	out, err := d.enc.String(s)
	if err != nil {
		return s
	}
	return out
}

func (d *doc) color(c rgb) { d.SetTextColor(c.r, c.g, c.b) }
func (d *doc) fill(c rgb)  { d.SetFillColor(c.r, c.g, c.b) }
func (d *doc) draw(c rgb)  { d.SetDrawColor(c.r, c.g, c.b) }

// fit truncates an already encoded string to width w.
func (d *doc) fit(s string, w float64) string {
	if d.GetStringWidth(s) <= w {
		return s
	}
	for len(s) > 0 && d.GetStringWidth(s+"...") > w {
		s = s[:len(s)-1]
	}
	return s + "..."
}

// ensure starts a new page when less than h millimetres are left.
func (d *doc) ensure(h float64) bool {
	if d.GetY()+h > d.pageH-d.bottom {
		d.AddPage()
		return true
	}
	return false
}

func (d *doc) section(title string) {
	d.ensure(24)
	d.Ln(4)
	d.SetFont(font, "B", 13)
	d.color(colText)
	d.CellFormat(d.width(), 7, d.tr(title), "", 1, "L", false, 0, "")
	d.draw(colAccent)
	d.SetLineWidth(0.5)
	y := d.GetY()
	d.Line(d.left, y, d.left+18, y)
	d.SetLineWidth(0.2)
	d.Ln(3)
}

func (d *doc) note(s string) {
	d.SetFont(font, "I", 9)
	d.color(colMuted)
	d.MultiCell(d.width(), 5, d.tr(s), "", "L", false)
}

type tile struct {
	label string
	value int
}

// tiles draws key figures in a grid of perRow columns.
func (d *doc) tiles(items []tile, perRow int) {
	gap := 3.0
	w := (d.width() - gap*float64(perRow-1)) / float64(perRow)
	h := 17.0
	rows := (len(items) + perRow - 1) / perRow
	d.ensure(float64(rows) * (h + gap))
	y0 := d.GetY()
	for i, t := range items {
		x := d.left + float64(i%perRow)*(w+gap)
		y := y0 + float64(i/perRow)*(h+gap)
		d.fill(colTile)
		d.Rect(x, y, w, h, "F")
		d.fill(colAccent)
		d.Rect(x, y, 1, h, "F")
		d.SetXY(x+4, y+2.5)
		d.SetFont(font, "B", 15)
		d.color(colText)
		d.CellFormat(w-6, 7, fmt.Sprint(t.value), "", 2, "L", false, 0, "")
		d.SetX(x + 4)
		d.SetFont(font, "", 8)
		d.color(colMuted)
		d.CellFormat(w-6, 4, d.tr(t.label), "", 0, "L", false, 0, "")
	}
	d.SetXY(d.left, y0+float64(rows)*(h+gap))
}

type series struct {
	name   string
	color  rgb
	values []int
}

// bars draws a grouped bar chart.
func (d *doc) bars(labels []string, data []series, h float64) {
	d.ensure(h + 14)
	x0, y0 := d.left+8, d.GetY()+6
	w := d.width() - 8
	maxV := 1
	for _, s := range data {
		for _, v := range s.values {
			maxV = max(maxV, v)
		}
	}
	step := niceStep(maxV)
	top := int(math.Ceil(float64(maxV)/float64(step))) * step

	// Legend.
	d.SetFont(font, "", 7.5)
	lx := d.left + d.width()
	for i := len(data) - 1; i >= 0; i-- {
		lw := d.GetStringWidth(data[i].name) + 7
		lx -= lw
		d.fill(data[i].color)
		d.Rect(lx, y0-5, 2.5, 2.5, "F")
		d.color(colMuted)
		d.Text(lx+3.5, y0-3, d.tr(data[i].name))
	}

	// Grid and axis labels.
	d.draw(colLine)
	for v := 0; v <= top; v += step {
		y := y0 + h - h*float64(v)/float64(top)
		d.Line(x0, y, x0+w, y)
		d.color(colMuted)
		s := fmt.Sprint(v)
		d.Text(x0-1.5-d.GetStringWidth(s), y+1, s)
	}

	slot := w / float64(len(labels))
	barW := math.Min(slot*0.8/float64(len(data)), 7)
	for i, label := range labels {
		gx := x0 + slot*float64(i) + (slot-barW*float64(len(data)))/2
		for j, s := range data {
			if v := s.values[i]; v > 0 {
				bh := h * float64(v) / float64(top)
				d.fill(s.color)
				d.Rect(gx+barW*float64(j), y0+h-bh, barW, bh, "F")
			}
		}
		d.color(colMuted)
		d.Text(x0+slot*float64(i)+(slot-d.GetStringWidth(label))/2, y0+h+4, label)
	}
	d.SetXY(d.left, y0+h+8)
}

func niceStep(maxV int) int {
	raw := float64(maxV) / 4
	mag := math.Pow(10, math.Floor(math.Log10(raw)))
	for _, m := range []float64{1, 2, 5, 10} {
		if raw <= m*mag {
			return max(1, int(m*mag))
		}
	}
	return max(1, int(10*mag))
}

type column struct {
	title string
	width float64 // fraction of the content width
	align string
}

type cell struct {
	text string
	link string
}

func c(text string) cell { return cell{text: text} }

// table draws rows with a header repeated on every page.
func (d *doc) table(cols []column, rows [][]cell) {
	const rowH = 5.6
	header := func() {
		d.SetFont(font, "B", 8)
		d.color(colMuted)
		d.draw(colLine)
		for _, col := range cols {
			d.CellFormat(col.width*d.width(), rowH, d.tr(col.title), "B", 0, col.align, false, 0, "")
		}
		d.Ln(rowH)
	}
	d.ensure(rowH * 3)
	header()
	for i, row := range rows {
		if d.ensure(rowH) {
			header()
		}
		if i%2 == 1 {
			d.fill(colZebra)
			d.Rect(d.left, d.GetY(), d.width(), rowH, "F")
		}
		for j, col := range cols {
			w := col.width * d.width()
			cl := row[j]
			d.SetFont(font, "", 8)
			d.color(colText)
			if cl.link != "" {
				d.color(colAccent)
			}
			d.CellFormat(w, rowH, d.fit(d.tr(cl.text), w-1.5), "", 0, col.align, false, 0, cl.link)
		}
		d.Ln(rowH)
	}
}
