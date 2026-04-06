package walletxlsx

import (
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"oledger/internal/models"
	"oledger/internal/stats"

	"github.com/xuri/excelize/v2"
)

var (
	ErrNoData     = errors.New("no transaction rows in spreadsheet")
	ErrBadHeader  = errors.New("missing required columns")
	ErrParseSheet = errors.New("failed to read sheet")
)

// Row is one imported ledger line after parsing (chronological order with stable tie-break).
type Row struct {
	When   time.Time
	Member string
	Type   models.TxType
	Amount float64
	Note   string
	SrcRow int // original 1-based Excel row for error messages
}

// ParseAndValidate reads the first worksheet, parses rows, sorts by time, derives members,
// and ensures the full sequence passes the same ledger rules as the app.
func ParseAndValidate(f *excelize.File) ([]Row, error) {
	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return nil, fmt.Errorf("%w: workbook has no sheets", ErrParseSheet)
	}
	sheet := sheets[0]
	rows, err := f.GetRows(sheet)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrParseSheet, err)
	}
	if len(rows) < 2 {
		return nil, ErrNoData
	}

	header := rows[0]
	colWhen, colMem, colTyp, colAmt, colNote := -1, -1, -1, -1, -1
	for i, h := range header {
		switch strings.ToLower(strings.TrimSpace(h)) {
		case "when":
			colWhen = i
		case "member":
			colMem = i
		case "type":
			colTyp = i
		case "amount":
			colAmt = i
		case "note":
			colNote = i
		}
	}
	if colWhen < 0 || colMem < 0 || colTyp < 0 || colAmt < 0 || colNote < 0 {
		return nil, fmt.Errorf("%w: need columns When, Member, Type, Amount, Note", ErrBadHeader)
	}

	get := func(r []string, ci int) string {
		if ci < len(r) {
			return strings.TrimSpace(r[ci])
		}
		return ""
	}

	var out []Row
	for ri := 1; ri < len(rows); ri++ {
		r := rows[ri]
		excelRow := ri + 1
		whenStr := get(r, colWhen)
		mem := get(r, colMem)
		typStr := strings.ToLower(get(r, colTyp))
		amtStr := get(r, colAmt)
		note := get(r, colNote)
		if whenStr == "" && mem == "" && typStr == "" && amtStr == "" && note == "" {
			continue
		}
		if whenStr == "" {
			return nil, fmt.Errorf("row %d: When is required", excelRow)
		}
		if mem == "" {
			return nil, fmt.Errorf("row %d: Member is required", excelRow)
		}
		when, err := parseWhen(whenStr)
		if err != nil {
			return nil, fmt.Errorf("row %d: When: %w", excelRow, err)
		}
		typ := models.TxType(typStr)
		switch typ {
		case models.TxDeposit, models.TxBorrow, models.TxReturn, models.TxWithdraw:
		default:
			return nil, fmt.Errorf("row %d: Type must be deposit, return, borrow, or withdraw", excelRow)
		}
		amtStr = strings.ReplaceAll(amtStr, ",", "")
		amt, err := strconv.ParseFloat(amtStr, 64)
		if err != nil || amt <= 0 || math.IsNaN(amt) || math.IsInf(amt, 0) {
			return nil, fmt.Errorf("row %d: Amount must be a positive number", excelRow)
		}
		out = append(out, Row{
			When:   when,
			Member: mem,
			Type:   typ,
			Amount: amt,
			Note:   note,
			SrcRow: excelRow,
		})
	}
	if len(out) == 0 {
		return nil, ErrNoData
	}

	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].When.Equal(out[j].When) {
			return out[i].When.Before(out[j].When)
		}
		return out[i].SrcRow < out[j].SrcRow
	})

	for i := 1; i < len(out); i++ {
		if out[i].When.Before(out[i-1].When) {
			return nil, fmt.Errorf("rows not in chronological order (Excel row %d is before row %d)", out[i].SrcRow, out[i-1].SrcRow)
		}
	}

	nameToFake := make(map[string]int64)
	var nextFake int64 = 1
	for _, row := range out {
		if _, ok := nameToFake[row.Member]; !ok {
			nameToFake[row.Member] = nextFake
			nextFake++
		}
	}

	seq := make([]models.TransactionRow, len(out))
	for i, row := range out {
		seq[i] = models.TransactionRow{
			Transaction: models.Transaction{
				ID:        int64(row.SrcRow),
				MemberID:  nameToFake[row.Member],
				Type:      row.Type,
				Amount:    row.Amount,
				Note:      row.Note,
				CreatedAt: row.When,
			},
			MemberName: row.Member,
		}
	}

	if err := stats.ValidateLedgerSequence(seq); err != nil {
		return nil, fmt.Errorf("invalid transaction sequence: %w", err)
	}

	return out, nil
}

func parseWhen(s string) (time.Time, error) {
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"2006-01-02",
	}
	for _, l := range layouts {
		if t, err := time.ParseInLocation(l, s, time.UTC); err == nil {
			return t.UTC(), nil
		}
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		if t, err2 := excelize.ExcelDateToTime(f, false); err2 == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("unrecognized date/time (use RFC3339 or Excel date)")
}

// WriteLedger writes transaction rows in the given order (e.g. newest-first for export).
func WriteLedger(w io.Writer, rows []models.TransactionRow) error {
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	sheet := f.GetSheetName(0)
	headers := []string{"When", "Member", "Type", "Amount", "Note"}
	for i, h := range headers {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		if err := f.SetCellStr(sheet, cell, h); err != nil {
			return err
		}
	}
	for i, t := range rows {
		r := i + 2
		_ = f.SetCellStr(sheet, cellAt(1, r), t.CreatedAt.UTC().Format(time.RFC3339Nano))
		_ = f.SetCellStr(sheet, cellAt(2, r), t.MemberName)
		_ = f.SetCellStr(sheet, cellAt(3, r), string(t.Type))
		if err := f.SetCellFloat(sheet, cellAt(4, r), t.Amount, -1, 64); err != nil {
			return err
		}
		_ = f.SetCellStr(sheet, cellAt(5, r), t.Note)
	}
	_, err := f.WriteTo(w)
	return err
}

func cellAt(col, row int) string {
	c, _ := excelize.CoordinatesToCellName(col, row)
	return c
}
