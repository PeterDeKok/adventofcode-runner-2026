AOC_EXECUTOR := go

build-d%:
	go build -o bin/solve .

run-d%-p1:
	@bin/solve $* 1 $(INPUT)

run-d%-p2:
	@bin/solve $* 2 $(INPUT)
