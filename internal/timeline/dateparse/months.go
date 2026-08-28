package dateparse

import (
	"strings"
	"time"
)

var monthNames = map[string]time.Month{
	"january": 1, "jan": 1, "janeiro": 1,
	"february": 2, "feb": 2, "fevereiro": 2,
	"march": 3, "mar": 3, "março": 3, "marco": 3,
	"april": 4, "apr": 4, "abril": 4,
	"may": 5, "maio": 5,
	"june": 6, "jun": 6, "junho": 6,
	"july": 7, "jul": 7, "julho": 7,
	"august": 8, "aug": 8, "agosto": 8,
	"september": 9, "sep": 9, "sept": 9, "setembro": 9,
	"october": 10, "oct": 10, "outubro": 10,
	"november": 11, "nov": 11, "novembro": 11,
	"december": 12, "dec": 12, "dezembro": 12,
}

func lookupMonth(s string) (time.Month, bool) {
	m, ok := monthNames[strings.ToLower(s)]
	return m, ok
}
