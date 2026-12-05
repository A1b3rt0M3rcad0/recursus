package financial

import (
	"errors"
	"testing"
)

func TestAmountUsesExactDecimalArithmetic(t *testing.T) {
	one, err := ParseAmount("0.10")
	if err != nil {
		t.Fatal(err)
	}
	two, err := ParseAmount("0.20")
	if err != nil {
		t.Fatal(err)
	}
	sum, err := one.Add(two)
	if err != nil {
		t.Fatal(err)
	}
	if sum.String() != "0.30" {
		t.Fatalf("0.10 + 0.20 = %s, want 0.30", sum)
	}

	large, err := ParseAmount("999999999999999999.99")
	if err != nil || large.String() != "999999999999999999.99" {
		t.Fatalf("maximum NUMERIC(20,2) value was not preserved: %q, %v", large, err)
	}
	if _, err := large.Add(two); !errors.Is(err, ErrInvalidAmount) {
		t.Fatalf("addition beyond NUMERIC(20,2) must fail, got %v", err)
	}
}

func TestAmountRejectsImpreciseAndInvalidInput(t *testing.T) {
	for _, value := range []string{"", "-1.00", "+1.00", "1.001", "1e3", "1000000000000000000.00", ".25", "1."} {
		if _, err := ParseAmount(value); !errors.Is(err, ErrInvalidAmount) {
			t.Errorf("ParseAmount(%q) error = %v, want ErrInvalidAmount", value, err)
		}
	}
}

func TestBalanceIsUnknownWithoutCompleteCoverageAndDoesNotClampNegative(t *testing.T) {
	received, _ := ParseAmount("140000.00")
	paid, _ := ParseAmount("0.00")
	unknown, err := CalculateBalance(received, paid, CoveragePartial, CoverageComplete)
	if err != nil {
		t.Fatal(err)
	}
	if unknown.Amount != nil || unknown.Completeness != CoverageUnknown {
		t.Fatalf("partial coverage must yield unknown balance, got %+v", unknown)
	}

	complete, err := CalculateBalance(received, paid, CoverageComplete, CoverageComplete)
	if err != nil {
		t.Fatal(err)
	}
	if complete.Amount == nil || complete.Amount.String() != "140000.00" {
		t.Fatalf("complete zero-paid example balance = %v, want 140000.00", complete.Amount)
	}

	spent, _ := ParseAmount("150000.00")
	negative, err := CalculateBalance(received, spent, CoverageComplete, CoverageComplete)
	if err != nil {
		t.Fatal(err)
	}
	if negative.Amount == nil || negative.Amount.String() != "-10000.00" {
		t.Fatalf("negative balance must remain visible, got %v", negative.Amount)
	}
}
