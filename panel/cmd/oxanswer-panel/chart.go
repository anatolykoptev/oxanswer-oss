package main

import (
	"fmt"
	"strconv"
)

// A small server-side SVG bar chart with labelled axes: go-panel has Sparkline (80x20, no axes) and
// FunnelView (one row per bar, no scale), neither of which reads as a trend. No JS, no library.
// The numbers in the markup are formatted here from ints; labels reach the SVG only through templ's
// escaping. Reused by any page: build a Chart, render @BarChart(c).

// ChartBar is one bar. Note is extra hover text (a partial week, for instance).
type ChartBar struct {
	Label string
	Value int
	Note  string
}

// Chart is what BarChart draws. Unit names what a bar counts ("deep fetches", "call taps").
type Chart struct {
	Title, Unit string
	Bars        []ChartBar
}

const (
	chartW, chartH        = 360, 200
	chartLeft, chartRight = 34, 8
	chartTop, chartBottom = 24, 38
	chartMaxLabels        = 8 // more bars than this: every other x label is dropped
	chartBarFill          = 0.62
	chartTicks            = 2 // gridlines above zero
)

type chartBarGeom struct {
	X, Y, W, H, CX string
	Label, Value   string
	Hover          string
	ShowLabel      bool
}

type chartTick struct{ Y, Label string }

type chartGeom struct {
	ViewBox, Aria       string
	PlotLeft, PlotRight string
	BaseY               string
	Bars                []chartBarGeom
	Ticks               []chartTick
	LabelY, ValueDY     string
	Empty               bool
}

func f1(v float64) string { return strconv.FormatFloat(v, 'f', 1, 64) }

// niceMax rounds the tallest bar up to 1, 2 or 5 times a power of ten, so the gridlines fall on round numbers.
func niceMax(m int) int {
	if m <= 0 {
		return 1
	}
	p := 1
	for p*10 <= m {
		p *= 10
	}
	for _, k := range []int{1, 2, 5, 10} {
		if k*p >= m {
			return k * p
		}
	}
	return 10 * p
}

func chartLayout(c Chart) chartGeom {
	g := chartGeom{ViewBox: fmt.Sprintf("0 0 %d %d", chartW, chartH), Empty: len(c.Bars) == 0}
	plotW := float64(chartW - chartLeft - chartRight)
	plotH := float64(chartH - chartTop - chartBottom)
	base := float64(chartTop) + plotH
	g.PlotLeft, g.PlotRight, g.BaseY = f1(chartLeft), f1(float64(chartW-chartRight)), f1(base)
	g.LabelY, g.ValueDY = f1(base+16), "-5"
	maxV := 0
	for _, b := range c.Bars {
		maxV = max(maxV, b.Value)
	}
	top := niceMax(maxV)
	for i := 0; i <= chartTicks; i++ {
		v := top * i / chartTicks
		g.Ticks = append(g.Ticks, chartTick{Y: f1(base - plotH*float64(v)/float64(top)), Label: strconv.Itoa(v)})
	}
	slot := plotW / float64(max(len(c.Bars), 1))
	bw := slot * chartBarFill
	stride := 1
	if len(c.Bars) > chartMaxLabels {
		stride = 2
	}
	for i, b := range c.Bars {
		h := plotH * float64(b.Value) / float64(top)
		x := float64(chartLeft) + slot*float64(i) + (slot-bw)/2
		hover := fmt.Sprintf("%s: %d %s", b.Label, b.Value, c.Unit)
		if b.Note != "" {
			hover += " (" + b.Note + ")"
		}
		g.Bars = append(g.Bars, chartBarGeom{X: f1(x), Y: f1(base - h), W: f1(bw), H: f1(h), CX: f1(x + bw/2),
			Label: b.Label, Value: strconv.Itoa(b.Value), Hover: hover, ShowLabel: i%stride == 0 || (i == len(c.Bars)-1 && (i-1)%stride != 0)}) // the last label unless its neighbour is drawn: they would overlap
	}
	g.Aria = c.Title + ": "
	for i, b := range c.Bars {
		if i > 0 {
			g.Aria += ", "
		}
		g.Aria += fmt.Sprintf("%s %d", b.Label, b.Value)
	}
	return g
}
