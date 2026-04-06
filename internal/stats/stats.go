package stats

import (
	"errors"
	"math"
	"sort"
	"strings"

	"oledger/internal/models"
)

var (
	ErrTransactionNotFound = errors.New("transaction not found")

	ErrInvalidAmount      = errors.New("amount must be positive")
	ErrDepositBothZero    = errors.New("enter new capital and/or repayment")
	ErrReturnOverBorrowed = errors.New("cannot return more than currently borrowed")
	ErrBorrowOverWallet   = errors.New("not enough cash in the wallet to borrow")
	ErrWithdrawOverShare  = errors.New("cannot withdraw more than your share")
	ErrWithdrawWallet     = errors.New("not enough cash in the wallet for this withdrawal")
)

type ledger struct {
	wallet float64
	share  map[int64]float64
	held   map[int64]float64
}

func newLedger() ledger {
	return ledger{
		share: make(map[int64]float64),
		held:  make(map[int64]float64),
	}
}

func sortTxns(txns []models.TransactionRow) []models.TransactionRow {
	sorted := append([]models.TransactionRow(nil), txns...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].CreatedAt.Equal(sorted[j].CreatedAt) {
			return sorted[i].ID < sorted[j].ID
		}
		return sorted[i].CreatedAt.Before(sorted[j].CreatedAt)
	})
	return sorted
}

func replay(sorted []models.TransactionRow) ledger {
	s := newLedger()
	for _, t := range sorted {
		switch t.Type {
		case models.TxDeposit:
			s.wallet += t.Amount
			s.share[t.MemberID] += t.Amount
		case models.TxBorrow:
			s.wallet -= t.Amount
			s.held[t.MemberID] += t.Amount
		case models.TxReturn:
			s.wallet += t.Amount
			s.held[t.MemberID] -= t.Amount
		case models.TxWithdraw:
			s.share[t.MemberID] -= t.Amount
			s.wallet -= t.Amount
		}
	}
	return s
}

func sumHeld(s ledger) float64 {
	var t float64
	for _, v := range s.held {
		t += v
	}
	return t
}

// ValidateReplayedLedger ensures replayed history has no negative wallet, share, or held borrow.
func ValidateReplayedLedger(txns []models.TransactionRow) error {
	st := replay(sortTxns(txns))
	if st.wallet < -1e-6 {
		return errors.New("wallet balance would become negative; adjust or remove other transactions first")
	}
	for _, h := range st.held {
		if h < -1e-6 {
			return errors.New("borrowed balances would become inconsistent; adjust or remove other transactions first")
		}
	}
	for _, sh := range st.share {
		if sh < -1e-6 {
			return errors.New("a member's share would become negative; adjust or remove other transactions first")
		}
	}
	return nil
}

// ValidateDepositSplit checks a deposit action: optional new capital and/or repayment of borrow.
// Both amounts may be zero only together (rejected). Repayment cannot exceed current borrowed (held).
func ValidateDepositSplit(existing []models.TransactionRow, memberID int64, newCapital, repayBorrow float64) error {
	if err := validateNonNegAmounts(newCapital, repayBorrow); err != nil {
		return err
	}
	if newCapital == 0 && repayBorrow == 0 {
		return ErrDepositBothZero
	}
	if repayBorrow > 0 {
		st := replay(sortTxns(existing))
		if st.held[memberID]+1e-6 < repayBorrow {
			return ErrReturnOverBorrowed
		}
	}
	return nil
}

func validateNonNegAmounts(vals ...float64) error {
	for _, v := range vals {
		if v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
			return ErrInvalidAmount
		}
	}
	return nil
}

// ValidateNext checks a single-transaction operation (not the combined deposit form).
func ValidateNext(existing []models.TransactionRow, memberID int64, typ models.TxType, amount float64) error {
	if amount <= 0 || math.IsNaN(amount) || math.IsInf(amount, 0) {
		return ErrInvalidAmount
	}
	st := replay(sortTxns(existing))
	switch typ {
	case models.TxBorrow:
		if st.wallet+1e-6 < amount {
			return ErrBorrowOverWallet
		}
		return nil
	case models.TxReturn:
		if st.held[memberID]+1e-6 < amount {
			return ErrReturnOverBorrowed
		}
		return nil
	case models.TxWithdraw:
		if st.share[memberID]+1e-6 < amount {
			return ErrWithdrawOverShare
		}
		if st.wallet+1e-6 < amount {
			return ErrWithdrawWallet
		}
		return nil
	default:
		return errors.New("unknown transaction type")
	}
}

// ValidateLedgerSequence replays txns in chronological order and checks each row could have
// been applied at that point (same rules as creating transactions). Use after edits or reorder checks.
func ValidateLedgerSequence(txns []models.TransactionRow) error {
	sorted := sortTxns(txns)
	for i := range sorted {
		prior := sorted[:i]
		t := sorted[i]
		switch t.Type {
		case models.TxDeposit:
			if err := ValidateDepositSplit(prior, t.MemberID, t.Amount, 0); err != nil {
				return err
			}
		case models.TxBorrow, models.TxReturn, models.TxWithdraw:
			if err := ValidateNext(prior, t.MemberID, t.Type, t.Amount); err != nil {
				return err
			}
		default:
			return errors.New("unknown transaction type")
		}
	}
	return ValidateReplayedLedger(sorted)
}

// ValidateTransactionEdit checks whether replacing txID with newAmount/newNote yields a valid ledger.
func ValidateTransactionEdit(all []models.TransactionRow, txID int64, newAmount float64, newNote string) ([]models.TransactionRow, error) {
	newNote = strings.TrimSpace(newNote)
	if newAmount <= 0 || math.IsNaN(newAmount) || math.IsInf(newAmount, 0) {
		return nil, ErrInvalidAmount
	}
	sorted := sortTxns(all)
	out := make([]models.TransactionRow, 0, len(sorted))
	found := false
	for _, t := range sorted {
		if t.ID == txID {
			u := t
			u.Amount = newAmount
			u.Note = newNote
			out = append(out, u)
			found = true
		} else {
			out = append(out, t)
		}
	}
	if !found {
		return nil, ErrTransactionNotFound
	}
	if err := ValidateLedgerSequence(out); err != nil {
		return nil, err
	}
	return out, nil
}

// ComputeWalletStats replays the ledger and builds dashboard numbers and member breakdowns.
func ComputeWalletStats(txns []models.TransactionRow, members []models.Member) models.WalletStats {
	sorted := sortTxns(txns)
	st := replay(sorted)

	heldOutside := sumHeld(st)
	totalWorth := st.wallet + heldOutside

	slices := make([]models.MemberSlice, 0, len(members))
	for _, m := range members {
		sh := st.share[m.ID]
		held := st.held[m.ID]
		if held < 0 {
			held = 0
		}
		pct := 0.0
		if totalWorth > 0 {
			pct = (sh / totalWorth) * 100
		}
		slices = append(slices, models.MemberSlice{
			MemberID:    m.ID,
			Name:        m.Name,
			Share:       sh,
			HeldOutside: held,
			SharePct:    pct,
		})
	}
	sort.Slice(slices, func(i, j int) bool { return slices[i].Name < slices[j].Name })

	history := append([]models.TransactionRow(nil), sorted...)
	sort.Slice(history, func(i, j int) bool {
		if history[i].CreatedAt.Equal(history[j].CreatedAt) {
			return history[i].ID > history[j].ID
		}
		return history[i].CreatedAt.After(history[j].CreatedAt)
	})

	return models.WalletStats{
		BalanceInWallet:  st.wallet,
		HeldOutsideTotal: heldOutside,
		TotalWorth:       totalWorth,
		Members:          slices,
		Transactions:     history,
	}
}
