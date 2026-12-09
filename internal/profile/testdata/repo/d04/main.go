package main

import (
	"fmt"
	"strings"

	"example.com/invented/lib"
)

type grid struct{ cells []int }

func (g *grid) at(i int) int { return g.cells[i%len(g.cells)] }

func solve(part int, input string) (int, error) {
	m := map[int]int{}
	for i, f := range strings.Fields(input) {
		m[i] = len(f)
	}
	g := &grid{cells: make([]int, len(m)+1)}
	s := 0
	for i := range 1000 {
		s += lib.Neighbors(m, i) + g.at(i)
	}
	return s + len(fmt.Sprint(s)), nil
}

func main() {}
