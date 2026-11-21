// Command solve answers the fake server's invented puzzle:
//
//	solve DAY PART INPUT
package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

func main() {
	if len(os.Args) != 4 {
		fmt.Fprintln(os.Stderr, "usage: solve DAY PART INPUT")
		os.Exit(2)
	}
	day, _ := strconv.Atoi(os.Args[1])
	part, _ := strconv.Atoi(os.Args[2])
	data, err := os.ReadFile(os.Args[3])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	start := time.Now()
	sum := 0
	for _, f := range strings.Fields(string(data)) {
		n, _ := strconv.Atoi(f)
		sum += n
	}
	if part == 2 {
		sum *= day
	}
	fmt.Fprintf(os.Stderr, "{\"aoc_timing_ns\": %d}\n", time.Since(start).Nanoseconds())
	fmt.Println(sum)
}
