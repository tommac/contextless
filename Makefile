.PHONY: build test test-race test-memory-studies demo fmt vet clean

BIN := bin/cx

build:
	@mkdir -p bin
	go build -o $(BIN) ./cmd/cx

test:
	go test ./... -count=1

test-race:
	go test -race -timeout 20m ./... -count=1

test-memory-studies: build
	python3 -B -m unittest discover -s docs/experiments/longmem
	python3 -B -m unittest discover -s docs/experiments/answer_pairs
	python3 -B -m unittest discover -s examples/atlas-reopen
	python3 -B -m unittest discover -s examples/obsidian/failure-notes
	python3 -B -m unittest discover -s examples/public-benchmark
	python3 -B -m unittest discover -s examples/bitter-lesson-bench
	python3 -B -m unittest discover -s examples/thought-collider
	python3 -B -m unittest discover -s reports/2026-12-06-bitter-lesson-live-answers/scripts -p "test_*.py"
	python3 -B reports/2026-12-06-bitter-lesson-live-answers/scripts/run_live_eval.py --verify-results > /dev/null
	python3 -I -B papers/bitter-lesson-2026/verify_bitter_lesson.py > /dev/null
	python3 -I -B papers/higher-categorical-collider-2026/verify_higher_collider.py > /dev/null
	python3 -B examples/atlas-reopen/verify.py --cx ./$(BIN)
	python3 -B examples/obsidian/failure-notes/study.py replay
	python3 -B examples/obsidian/failure-notes/transfer.py --ledger-only
ifdef LOCOMO_DATA
	python3 -B docs/experiments/answer_pairs/pilot.py "$(LOCOMO_DATA)" docs/experiments/answer_pairs/recorded
	python3 -B docs/experiments/answer_pairs/pilot.py "$(LOCOMO_DATA)" docs/experiments/answer_pairs/confirmation/recorded --confirmation
	python3 -B docs/experiments/answer_pairs/pilot.py "$(LOCOMO_DATA)" docs/experiments/answer_pairs/fresh/recorded --fresh
	python3 -B examples/obsidian/failure-notes/transfer.py "$(LOCOMO_DATA)"
endif
ifdef LONGMEMOS_VERDICTS
	python3 -B docs/experiments/answer_pairs/pairs.py vendor "$(LONGMEMOS_VERDICTS)" | diff - docs/experiments/answer_pairs/vendor.json
endif

demo: build
	./$(BIN) demo

fmt:
	gofmt -w cmd internal

vet:
	go vet ./...

clean:
	rm -rf bin
