build:
	go build -o deployguard .

test:
	go test ./...
	go vet ./...

demo:
	python3 demo/run.py

.PHONY: build test demo
