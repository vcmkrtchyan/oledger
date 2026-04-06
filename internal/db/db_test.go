package db

import (
	"context"
	"errors"
	"testing"

	"oledger/internal/models"
)

func TestDeleteMemberSuccess(t *testing.T) {
	ctx := context.Background()
	d, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	wid, err := CreateWallet(ctx, d, "W")
	if err != nil {
		t.Fatal(err)
	}
	mA, err := CreateMember(ctx, d, wid, "A")
	if err != nil {
		t.Fatal(err)
	}
	mB, err := CreateMember(ctx, d, wid, "B")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := AddTransaction(ctx, d, wid, mA, models.TxDeposit, 100, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := AddTransaction(ctx, d, wid, mB, models.TxDeposit, 50, ""); err != nil {
		t.Fatal(err)
	}

	if err := DeleteMember(ctx, d, wid, mB); err != nil {
		t.Fatalf("DeleteMember B: %v", err)
	}

	members, err := ListMembers(ctx, d, wid)
	if err != nil {
		t.Fatal(err)
	}
	if len(members) != 1 || members[0].ID != mA {
		t.Fatalf("members = %+v", members)
	}
	txns, err := ListTransactions(ctx, d, wid)
	if err != nil {
		t.Fatal(err)
	}
	if len(txns) != 1 || txns[0].MemberID != mA {
		t.Fatalf("txns = %+v", txns)
	}
}

func TestDeleteMemberRejectsWhenOthersDependOnTheirCapital(t *testing.T) {
	ctx := context.Background()
	d, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	wid, err := CreateWallet(ctx, d, "W")
	if err != nil {
		t.Fatal(err)
	}
	mA, err := CreateMember(ctx, d, wid, "A")
	if err != nil {
		t.Fatal(err)
	}
	mB, err := CreateMember(ctx, d, wid, "B")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := AddTransaction(ctx, d, wid, mA, models.TxDeposit, 100, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := AddTransaction(ctx, d, wid, mB, models.TxBorrow, 40, ""); err != nil {
		t.Fatal(err)
	}

	err = DeleteMember(ctx, d, wid, mA)
	if err == nil {
		t.Fatal("expected error removing funder while borrow stands")
	}
	if !errors.Is(err, ErrInvalidLedgerAfterMemberRemoval) {
		t.Fatalf("got %v", err)
	}

	txns, _ := ListTransactions(ctx, d, wid)
	if len(txns) != 2 {
		t.Fatalf("txns should be unchanged, got %d", len(txns))
	}
}
