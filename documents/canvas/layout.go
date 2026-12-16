package canvas

import (
	"math"
	"unicode"
)

type area struct{ low, high point }

func (a *area) hold(points ...point) {
	for _, p := range points {
		a.low = point{min(a.low.x, p.x), min(a.low.y, p.y)}
		a.high = point{max(a.high.x, p.x), max(a.high.y, p.y)}
	}
}

type line struct {
	route
	widest float64
}

func layOut(b board) ([]line, area) {
	held := area{low: point{math.Inf(1), math.Inf(1)}, high: point{math.Inf(-1), math.Inf(-1)}}
	for _, n := range b.nodes {
		held.hold(point{float64(n.x), float64(n.y)}, point{float64(n.x + n.width), float64(n.y + n.height)})
	}
	lines := make([]line, 0, len(b.edges))
	stacked := map[[2]point]float64{}
	for _, e := range b.edges {
		l := line{route: newRoute(e, b.nodes), widest: labelWide}
		if l.startSide%2 == 1 && (l.startSide+2)%4 == l.endSide {
			l.widest = min(max(math.Abs(l.end.x-l.start.x)-2*arrowLong, labelNarrow), labelWide)
		}
		held.hold(l.reach...)
		if e.label != "" {
			wide, tall := labelSize(e.label, l.widest)
			along := [2]point{l.start, l.end}
			if l.end.x < l.start.x || l.end.x == l.start.x && l.end.y < l.start.y {
				along = [2]point{l.end, l.start}
			}
			if below, found := stacked[along]; found {
				l.middle.y = below + tall/2
			}
			stacked[along] = l.middle.y + tall/2 + 4
			held.hold(l.middle.plus(point{wide, tall}, -.5), l.middle.plus(point{wide, tall}, .5))
		}
		lines = append(lines, l)
	}
	held.low = point{math.Floor(held.low.x) - margin, math.Floor(held.low.y) - margin}
	held.high = point{math.Ceil(held.high.x) + margin, math.Ceil(held.high.y) + margin}
	return lines, held
}

func labelSize(text string, widest float64) (wide, tall float64) {
	for _, r := range text {
		if r <= unicode.MaxLatin1 {
			wide += letterWide
		} else {
			wide += otherWide
		}
	}
	rows := 1.0
	if room := widest - labelLine; wide > room {
		rows, wide = math.Ceil(wide/room)+1, room
	}
	return wide + labelLine, min(rows*labelLine+6, labelTall)
}
