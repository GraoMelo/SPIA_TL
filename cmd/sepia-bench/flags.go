package main

import "strings"

func reorderArgs(args []string) []string {
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			pos = append(pos, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(a, "-") {
			pos = append(pos, a)
			continue
		}
		flags = append(flags, a)
		if strings.Contains(a, "=") || isBoolFlag(a) {
			continue
		}
		if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
			i++
			flags = append(flags, args[i])
		}
	}
	out := make([]string, 0, len(flags)+len(pos))
	out = append(out, flags...)
	out = append(out, pos...)
	return out
}

func isBoolFlag(a string) bool {
	switch strings.TrimLeft(a, "-") {
	case "force", "profile", "h", "help":
		return true
	default:
		return false
	}
}
