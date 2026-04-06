package stats

import (
	"testing"
	"time"

	"oledger/internal/models"
)

func TestFourDepositsAndBorrow(t *testing.T) {
	members := []models.Member{
		{ID: 1, Name: "A"},
		{ID: 2, Name: "B"},
		{ID: 3, Name: "C"},
		{ID: 4, Name: "D"},
	}
	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	tx := []models.TransactionRow{
		{Transaction: models.Transaction{ID: 1, MemberID: 1, Type: models.TxDeposit, Amount: 100_000, CreatedAt: base}, MemberName: "A"},
		{Transaction: models.Transaction{ID: 2, MemberID: 2, Type: models.TxDeposit, Amount: 100_000, CreatedAt: base.Add(time.Minute)}, MemberName: "B"},
		{Transaction: models.Transaction{ID: 3, MemberID: 3, Type: models.TxDeposit, Amount: 100_000, CreatedAt: base.Add(2 * time.Minute)}, MemberName: "C"},
		{Transaction: models.Transaction{ID: 4, MemberID: 4, Type: models.TxDeposit, Amount: 100_000, CreatedAt: base.Add(3 * time.Minute)}, MemberName: "D"},
		{Transaction: models.Transaction{ID: 5, MemberID: 1, Type: models.TxBorrow, Amount: 200_000, CreatedAt: base.Add(4 * time.Minute)}, MemberName: "A"},
	}
	st := ComputeWalletStats(tx, members)
	if st.BalanceInWallet != 200_000 {
		t.Fatalf("wallet = %v want 200000", st.BalanceInWallet)
	}
	if st.HeldOutsideTotal != 200_000 {
		t.Fatalf("held total = %v want 200000", st.HeldOutsideTotal)
	}
	if st.TotalWorth != 400_000 {
		t.Fatalf("total = %v want 400000", st.TotalWorth)
	}
	byName := map[string]models.MemberSlice{}
	for _, m := range st.Members {
		byName[m.Name] = m
	}
	for _, name := range []string{"A", "B", "C", "D"} {
		sh := byName[name].Share
		if sh != 100_000 {
			t.Fatalf("%s share = %v want 100000", name, sh)
		}
	}
	if byName["A"].HeldOutside != 200_000 {
		t.Fatalf("A held = %v want 200000", byName["A"].HeldOutside)
	}
	for _, name := range []string{"B", "C", "D"} {
		if byName[name].HeldOutside != 0 {
			t.Fatalf("%s held = %v want 0", name, byName[name].HeldOutside)
		}
	}
}

func TestBorrowRejectsOverWallet(t *testing.T) {
	tx := []models.TransactionRow{
		{Transaction: models.Transaction{MemberID: 1, Type: models.TxDeposit, Amount: 50, CreatedAt: time.Now()}},
	}
	err := ValidateNext(tx, 1, models.TxBorrow, 100)
	if err != ErrBorrowOverWallet {
		t.Fatalf("got %v want ErrBorrowOverWallet", err)
	}
}

func TestReturnRejectsOverBorrowed(t *testing.T) {
	tx := []models.TransactionRow{
		{Transaction: models.Transaction{MemberID: 1, Type: models.TxDeposit, Amount: 100, CreatedAt: time.Now()}},
		{Transaction: models.Transaction{MemberID: 1, Type: models.TxBorrow, Amount: 40, CreatedAt: time.Now()}},
	}
	err := ValidateNext(tx, 1, models.TxReturn, 50)
	if err != ErrReturnOverBorrowed {
		t.Fatalf("got %v want ErrReturnOverBorrowed", err)
	}
}

func TestBorrowThenReturnAndNewCapital(t *testing.T) {
	members := []models.Member{{ID: 1, Name: "A"}}
	base := time.Date(2026, 2, 1, 12, 0, 0, 0, time.UTC)
	tx := []models.TransactionRow{
		{Transaction: models.Transaction{ID: 1, MemberID: 1, Type: models.TxDeposit, Amount: 100_000, CreatedAt: base}, MemberName: "A"},
		{Transaction: models.Transaction{ID: 2, MemberID: 1, Type: models.TxBorrow, Amount: 100_000, CreatedAt: base.Add(time.Minute)}, MemberName: "A"},
		{Transaction: models.Transaction{ID: 3, MemberID: 1, Type: models.TxReturn, Amount: 25_000, CreatedAt: base.Add(2 * time.Minute)}, MemberName: "A"},
		{Transaction: models.Transaction{ID: 4, MemberID: 1, Type: models.TxDeposit, Amount: 25_000, CreatedAt: base.Add(2 * time.Minute)}, MemberName: "A"},
	}
	st := ComputeWalletStats(tx, members)
	if st.Members[0].Share != 125_000 {
		t.Fatalf("share = %v want 125000", st.Members[0].Share)
	}
	if st.Members[0].HeldOutside != 75_000 {
		t.Fatalf("held = %v want 75000", st.Members[0].HeldOutside)
	}
	if st.BalanceInWallet != 50_000 {
		t.Fatalf("wallet = %v want 50000", st.BalanceInWallet)
	}
}

func TestValidateReplayedLedgerOK(t *testing.T) {
	base := time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC)
	tx := []models.TransactionRow{
		{Transaction: models.Transaction{MemberID: 1, Type: models.TxDeposit, Amount: 100, CreatedAt: base}, MemberName: "A"},
	}
	if err := ValidateReplayedLedger(tx); err != nil {
		t.Fatal(err)
	}
	if err := ValidateReplayedLedger(nil); err != nil {
		t.Fatal(err)
	}
}

func TestValidateReplayedLedgerNegativeWallet(t *testing.T) {
	base := time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC)
	tx := []models.TransactionRow{
		{Transaction: models.Transaction{MemberID: 1, Type: models.TxBorrow, Amount: 50, CreatedAt: base}, MemberName: "A"},
	}
	if err := ValidateReplayedLedger(tx); err == nil {
		t.Fatal("expected error for negative wallet")
	}
}

func TestValidateDepositSplit(t *testing.T) {
	base := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	tx := []models.TransactionRow{
		{Transaction: models.Transaction{MemberID: 1, Type: models.TxDeposit, Amount: 100, CreatedAt: base}, MemberName: "A"},
		{Transaction: models.Transaction{MemberID: 1, Type: models.TxBorrow, Amount: 100, CreatedAt: base.Add(time.Minute)}, MemberName: "A"},
	}
	if err := ValidateDepositSplit(tx, 1, 25, 25); err != nil {
		t.Fatal(err)
	}
	if err := ValidateDepositSplit(tx, 1, 0, 101); err != ErrReturnOverBorrowed {
		t.Fatalf("got %v", err)
	}
	if err := ValidateDepositSplit(tx, 1, 0, 0); err != ErrDepositBothZero {
		t.Fatalf("got %v", err)
	}
}

func TestValidateLedgerSequence(t *testing.T) {
	base := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	tx := []models.TransactionRow{
		{Transaction: models.Transaction{ID: 1, MemberID: 1, Type: models.TxDeposit, Amount: 100, CreatedAt: base}, MemberName: "A"},
		{Transaction: models.Transaction{ID: 2, MemberID: 1, Type: models.TxBorrow, Amount: 40, CreatedAt: base.Add(time.Minute)}, MemberName: "A"},
	}
	if err := ValidateLedgerSequence(tx); err != nil {
		t.Fatal(err)
	}
}

func TestValidateTransactionEditAmount(t *testing.T) {
	base := time.Date(2026, 5, 2, 12, 0, 0, 0, time.UTC)
	tx := []models.TransactionRow{
		{Transaction: models.Transaction{ID: 1, MemberID: 1, Type: models.TxDeposit, Amount: 100, CreatedAt: base}, MemberName: "A"},
		{Transaction: models.Transaction{ID: 2, MemberID: 1, Type: models.TxBorrow, Amount: 40, CreatedAt: base.Add(time.Minute)}, MemberName: "A"},
	}
	_, err := ValidateTransactionEdit(tx, 2, 101, "")
	if err != ErrBorrowOverWallet {
		t.Fatalf("got %v want ErrBorrowOverWallet", err)
	}
	_, err = ValidateTransactionEdit(tx, 2, 35, "note")
	if err != nil {
		t.Fatal(err)
	}
}
