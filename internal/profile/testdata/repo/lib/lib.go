package lib

func Neighbors(m map[int]int, k int) int {
	s := 0
	for d := -3; d <= 3; d++ {
		s += m[k+d]
	}
	return s
}
