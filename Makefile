# make tool       build build/si-tool (needs Go 1.27.3 or newer)
# make test       self-tests and unit tests; more of them run once private/ holds your files
# make simulate   the real program against a pretend controller in virtual machines (needs KVM, QEMU)
.PHONY: tool test simulate
tool:
	mkdir -p build
	cd flasher && CGO_ENABLED=0 go build -trimpath -buildvcs=false -o ../build/si-tool .

test:
	python3 wingman/brook_fw.py selftest
	python3 laptop/ps5_wake.py selftest
	for f in vader/*.sh simulation/*.sh research/*/*.sh; do bash -n $$f || exit 1; done
	cd flasher && go vet ./... && \
	  { [ ! -e ../private/SI-wake-image.bin ] || export VADER5_WAKE_DIR=$(CURDIR)/private; go test ./...; }

simulate:
	simulation/vm-all.sh
