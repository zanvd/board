VERSION  ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
REPO     ?= zanvd/board
DATA_DIR ?= $(CURDIR)/data
ADDR     ?= 127.0.0.1:7878

LDFLAGS = -X 'board/version.Version=$(VERSION)' -X 'board/version.Repo=$(REPO)' -X 'main.dataDir=$(DATA_DIR)'

.PHONY: check-data-dir
check-data-dir:
ifeq ($(filter /%,$(DATA_DIR)),)
	$(error DATA_DIR must be an absolute path, got "$(DATA_DIR)")
endif

.PHONY: build
build: check-data-dir
	cd src && go build -ldflags "$(LDFLAGS)" -o ../bin/board ./cmd/board

.PHONY: run
run: build
	./bin/board

.PHONY: serve
serve: build
	./bin/board serve -addr '$(ADDR)'

.PHONY: test
test:
	cd src && go test ./...

.PHONY: vet
vet:
	cd src && go vet ./...

.PHONY: fmt
fmt:
	cd src && gofmt -w .

.PHONY: tidy
tidy:
	cd src && go mod tidy

.PHONY: clean
clean:
	rm -rf bin
