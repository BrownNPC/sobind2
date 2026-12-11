bind:
	@CGO_ENABLED=1 go run . -pkg main -o generated/$(name).go testdata/src/$(name).h

test:
	@CGO_ENABLED=1 go test .
