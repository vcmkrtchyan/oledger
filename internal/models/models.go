package models

import "time"

type Wallet struct {
	ID        int64
	Name      string
	CreatedAt time.Time
}

type Member struct {
	ID        int64
	WalletID  int64
	Name      string
	CreatedAt time.Time
}

type TxType string

const (
	TxDeposit  TxType = "deposit"  // new capital: wallet up, share up
	TxBorrow   TxType = "borrow"   // take cash out; share unchanged; held up
	TxReturn   TxType = "return"   // repay borrow: wallet up, held down; share unchanged
	TxWithdraw TxType = "withdraw" // redeem share; wallet down, share down
)

type Transaction struct {
	ID        int64
	WalletID  int64
	MemberID  int64
	Type      TxType
	Amount    float64
	Note      string
	CreatedAt time.Time
}

type TransactionRow struct {
	Transaction
	MemberName string
}

type WalletStats struct {
	BalanceInWallet  float64
	HeldOutsideTotal float64
	TotalWorth       float64
	Members          []MemberSlice
	Transactions           []TransactionRow
}

type MemberSlice struct {
	MemberID       int64
	Name           string
	Share          float64 // equity in the pool
	HeldOutside    float64 // borrowed cash not yet returned
	SharePct       float64 // share / totalWorth * 100
}
