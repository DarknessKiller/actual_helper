package gxbank

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	monthYearRe = regexp.MustCompile(`(?i)^(?:January|February|March|April|May|June|July|August|September|October|November|December)\s+(\d{4})$`)
	dateRe      = regexp.MustCompile(`(?i)^\d{1,2}\s+(?:Jan(?:uary)?|Feb(?:ruary)?|Mar(?:ch)?|Apr(?:il)?|May|Jun(?:e)?|Jul(?:y)?|Aug(?:ust)?|Sep(?:tember)?|Oct(?:ober)?|Nov(?:ember)?|Dec(?:ember)?)\b(?:\s+\d{4})?$`)
	timeRe      = regexp.MustCompile(`^\d{1,2}:\d{2}\s*(?:AM|PM)$`)
	amountRe    = regexp.MustCompile(`^[+-][\d,]+\.\d{2}$`)
	balanceRe   = regexp.MustCompile(`^[\d,]+\.\d{2}$`)
)

// ParsePDFBlocks parses digital-extracted text where each field is on its own line.
// Transaction structure: date → time → description(s) → amount → balance
func ParsePDFBlocks(text string) ([]GXReport, error) {
	const marker = "Closing balance (RM)"
	idx := strings.Index(text, marker)
	if idx == -1 {
		return nil, errors.New("no transactions section found")
	}

	body := text[idx+len(marker):]
	lines := strings.Split(body, "\n")
	stmtMonth, stmtYear, ok := extractStatementMonthYear(text)
	if !ok {
		return nil, errors.New("no statement year found in document header")
	}

	// Skip to first date line
	startIdx := -1
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if dateRe.MatchString(trimmed) {
			startIdx = i
			break
		}
	}
	if startIdx == -1 {
		return nil, errors.New("no transaction blocks found in pdf body")
	}

	var reports []GXReport

	// State machine: expect date → time → description(s) → amount → balance
	type state int
	const (
		stIdle state = iota
		stAfterDate
		stAfterTime
		stInDesc
		stAfterAmount
	)

	st := stIdle
	var curDate string
	var curDesc []string
	var curAmount string
	var curIsCredit bool

	flush := func() {
		if curDate != "" && curAmount != "" && len(curDesc) > 0 {
			desc := strings.TrimSpace(strings.Join(curDesc, " "))
			if desc != "" && strings.ToLower(desc) != "opening balance" {
				reports = append(reports, GXReport{
					Date:        curDate,
					Description: desc,
					Amount:      curAmount,
					IsCredit:    curIsCredit,
				})
			}
		}
		curDate = ""
		curDesc = nil
		curAmount = ""
		curIsCredit = false
	}

	for _, line := range lines[startIdx:] {
		trimmed := strings.TrimSpace(line)

		// New date line always starts a new transaction (flush previous)
		if dateRe.MatchString(trimmed) {
			flush()
			fields := strings.Fields(trimmed)
			if len(fields) == 2 {
				curDate = dateWithInferredYear(trimmed, stmtMonth, stmtYear)
			} else {
				curDate = trimmed
			}
			st = stAfterDate
			continue
		}

		switch st {
		case stAfterDate:
			if timeRe.MatchString(trimmed) {
				st = stAfterTime
			}

		case stAfterTime:
			if amountRe.MatchString(trimmed) {
				// Opening balance: date → time → amount (no description)
				st = stIdle
			} else if strings.ToLower(trimmed) == "opening balance" {
				// Skip opening balance block entirely
				curDate = ""
				curDesc = nil
				st = stIdle
			} else {
				curDesc = append(curDesc, trimmed)
				st = stInDesc
			}

		case stInDesc:
			if amountRe.MatchString(trimmed) {
				curAmount = trimmed
				curIsCredit = strings.HasPrefix(trimmed, "+")
				st = stAfterAmount
			} else {
				curDesc = append(curDesc, trimmed)
			}

		case stAfterAmount:
			if balanceRe.MatchString(trimmed) {
				st = stIdle
			}
		}
	}
	flush()

	return reports, nil
}

func ExtractAccountName(text string) string {
	const header = "Statements of Accounts"
	lines := strings.Split(text, "\n")

	for i, line := range lines {
		if !strings.Contains(line, header) {
			continue
		}
		// Digital mode: account name on next non-empty line
		for j := i + 1; j < len(lines); j++ {
			name := strings.TrimSpace(lines[j])
			if name == "" {
				continue
			}
			if monthYearRe.MatchString(name) {
				continue // skip month/year line
			}
			if strings.HasPrefix(name, "Account number") {
				continue // skip account number line
			}
			return name
		}
	}

	return "GX Bank"
}

func ExtractStatementYear(text string) string {
	_, year, ok := extractStatementMonthYear(text)
	if !ok {
		return ""
	}
	return strconv.Itoa(year)
}

func extractStatementMonthYear(text string) (time.Month, int, bool) {
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.Join(strings.Fields(line), " ")
		if monthYearRe.MatchString(trimmed) {
			parsed, err := time.Parse("January 2006", trimmed)
			if err == nil {
				return parsed.Month(), parsed.Year(), true
			}
		}
	}
	return 0, 0, false
}

// dateWithInferredYear fills the year a date line omits. Only a December
// transaction on a January statement belongs to the previous year; every other
// year-less date stays in the statement year. This deliberately differs from
// dateutil.FormatDate, whose month>statement-month rule would move early-June
// transactions on a May statement into the previous year.
func dateWithInferredYear(dayMonth string, stmtMonth time.Month, stmtYear int) string {
	dayMonth = strings.Join(strings.Fields(dayMonth), " ")
	parsed, err := time.Parse("2 Jan", dayMonth)
	if err != nil {
		parsed, err = time.Parse("2 January", dayMonth)
	}
	if err != nil {
		return dayMonth + " " + strconv.Itoa(stmtYear)
	}
	if parsed.Month() == time.December && stmtMonth == time.January {
		stmtYear--
	}
	// The mirror case: an early-January transaction on a December statement
	// belongs to the next year.
	if parsed.Month() == time.January && stmtMonth == time.December {
		stmtYear++
	}
	return dayMonth + " " + strconv.Itoa(stmtYear)
}
