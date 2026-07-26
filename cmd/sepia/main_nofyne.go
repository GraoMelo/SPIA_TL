//go:build !fyne

package main

import "fmt"

func main() {
	fmt.Println("Sepia GUI is not included in this build. Build with: go build -tags fyne ./cmd/sepia")
}
