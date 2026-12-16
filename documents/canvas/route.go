package canvas

import (
	"fmt"
	"math"
	"strings"
)

type side int

const (
	noSide side = iota - 1
	top
	right
	bottom
	left
)

var (
	sides   = []string{"top", "right", "bottom", "left"}
	outward = [...]point{top: {0, -1}, right: {1, 0}, bottom: {0, 1}, left: {-1, 0}}
)

const (
	closest    = 24
	leastBend  = 25
	mostBend   = 250
	loopReach  = 40
	loopSpread = 20
	arrowLong  = 12
	arrowHalf  = 5
)

type point struct{ x, y float64 }

func (p point) plus(q point, times float64) point {
	return point{p.x + q.x*times, p.y + q.y*times}
}

func (p point) to(q point) float64 { return math.Hypot(q.x-p.x, q.y-p.y) }

func (p point) String() string { return number(p.x) + " " + number(p.y) }

func (n node) at(s side) point {
	x, y, w, h := float64(n.x), float64(n.y), float64(n.width), float64(n.height)
	return point{x + w/2 + outward[s].x*w/2, y + h/2 + outward[s].y*h/2}
}

func (n node) holds(p point) bool {
	return p.x > float64(n.x) && p.x < float64(n.x+n.width) && p.y > float64(n.y) && p.y < float64(n.y+n.height)
}

type route struct {
	start, end         point
	startSide, endSide side
	path               string
	middle             point
	reach              []point
}

func newRoute(e edge, nodes []node) route {
	from, to := nodes[e.from], nodes[e.to]
	var r route
	if e.from == e.to {
		r.startSide, r.endSide = loopSides(e.fromSide, e.toSide)
	} else {
		r.startSide, r.endSide = nearestSides(e, from, to)
	}
	r.start, r.end = from.at(r.startSide), to.at(r.endSide)
	out, back := outward[r.startSide], outward[r.endSide]
	if e.from == e.to && r.startSide != r.endSide {
		r.around(from, e)
		return r
	}
	bend := min(max(r.start.to(r.end)/2, leastBend), mostBend)
	aside := point{}
	if e.from == e.to {
		bend, aside = 2*loopReach, point{math.Abs(out.y), math.Abs(out.x)}
		r.start, r.end = r.start.plus(aside, -loopSpread/2), r.end.plus(aside, loopSpread/2)
	}
	c := curve{
		lineEnd(r.start, out, e.fromArrow), r.start.plus(out, bend).plus(aside, -loopSpread),
		r.end.plus(back, bend).plus(aside, loopSpread), lineEnd(r.end, back, e.toArrow),
	}
	r.path = fmt.Sprintf("M%sC%s %s %s", c[0], c[1], c[2], c[3])
	r.middle, r.reach = c.at(.5), c.extremes()
	return r
}

func lineEnd(p, out point, arrow bool) point {
	if arrow {
		return p.plus(out, arrowLong-2)
	}
	return p
}

func nearestSides(e edge, from, to node) (start, end side) {
	least := math.Inf(1)
	for a := top; a <= left; a++ {
		for b := top; b <= left; b++ {
			if e.fromSide != noSide && e.fromSide != a || e.toSide != noSide && e.toSide != b {
				continue
			}
			away := from.at(a).to(to.at(b))
			if to.holds(from.at(a).plus(outward[a], closest)) || from.holds(to.at(b).plus(outward[b], closest)) {
				away += 10 * farthest
			}
			if away < least {
				least, start, end = away, a, b
			}
		}
	}
	return start, end
}

func loopSides(from, to side) (start, end side) {
	switch {
	case from == noSide && to == noSide:
		return top, right
	case from == noSide:
		return (to + 3) % 4, to
	case to == noSide:
		return from, (from + 1) % 4
	}
	return from, to
}

func (r *route) around(n node, e edge) {
	step, steps := side(1), (r.endSide-r.startSide+4)%4
	if steps == 3 {
		step, steps = 3, 1
	}
	way := []point{lineEnd(r.start, outward[r.startSide], e.fromArrow), r.start.plus(outward[r.startSide], loopReach)}
	for s := r.startSide; steps > 0; steps-- {
		next := (s + step) % 4
		a, b := n.at(s), n.at(next)
		corner := point{a.x + b.x - n.at(top).x, a.y + b.y - n.at(left).y}
		way = append(way, corner.plus(outward[s], loopReach).plus(outward[next], loopReach))
		s = next
	}
	way = append(way, r.end.plus(outward[r.endSide], loopReach), lineEnd(r.end, outward[r.endSide], e.toArrow))
	var path strings.Builder
	path.WriteString("M" + way[0].String())
	for i := 1; i < len(way)-1; i++ {
		before, at, after := way[i-1], way[i], way[i+1]
		fmt.Fprintf(&path, "L%sQ%s %s", toward(at, before), at, toward(at, after))
	}
	path.WriteString("L" + way[len(way)-1].String())
	r.path, r.middle, r.reach = path.String(), toward(way[2], way[1]), way
}

func toward(p, q point) point {
	away := p.to(q)
	if away == 0 {
		return p
	}
	return p.plus(point{(q.x - p.x) / away, (q.y - p.y) / away}, min(away/2, loopSpread))
}

func arrow(tip point, s side) string {
	out := outward[s]
	base, across := tip.plus(out, arrowLong), point{out.y, out.x}
	return fmt.Sprintf("M%sL%s %sZ", tip, base.plus(across, arrowHalf), base.plus(across, -arrowHalf))
}

type curve [4]point

func (c curve) at(t float64) point {
	u := 1 - t
	return point{}.plus(c[0], u*u*u).plus(c[1], 3*u*u*t).plus(c[2], 3*u*t*t).plus(c[3], t*t*t)
}

func (c curve) extremes() []point {
	found := []point{c[0], c[3]}
	for _, v := range [][4]float64{{c[0].x, c[1].x, c[2].x, c[3].x}, {c[0].y, c[1].y, c[2].y, c[3].y}} {
		first, second, third := v[1]-v[0], v[2]-v[1], v[3]-v[2]
		for _, t := range roots(first-2*second+third, 2*(second-first), first) {
			if t > 0 && t < 1 {
				found = append(found, c.at(t))
			}
		}
	}
	return found
}

func roots(a, b, c float64) []float64 {
	if a == 0 {
		if b == 0 {
			return nil
		}
		return []float64{-c / b}
	}
	inner := b*b - 4*a*c
	if inner < 0 {
		return nil
	}
	root := math.Sqrt(inner)
	return []float64{(-b + root) / (2 * a), (-b - root) / (2 * a)}
}
