.PHONY: test e2e build build-windows build-linux build-fyne package package-windows clean

test:
	sh ./scripts/test.sh

e2e:
	sh ./scripts/test.sh --e2e-only

build:
	sh ./scripts/build.sh check

build-windows:
	sh ./scripts/build.sh windows

build-linux:
	sh ./scripts/build.sh linux

build-fyne:
	sh ./scripts/build.sh fyne

package:
	sh ./scripts/package.sh linux

package-windows:
	sh ./scripts/package.sh windows

clean:
	rm -rf ./dist ./.tmp-e2e
