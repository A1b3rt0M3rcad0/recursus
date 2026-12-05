package syncjobs

import (
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func validRequest() EnqueueRequest {
	return EnqueueRequest{
		SourceID: "SYNTHETIC", DatasetID: "unstable", RunKey: "daily:2026-12-04",
		Partitions: []string{"page:1", "page:2"}, Priority: 2, MaxAttempts: 3,
		Coverage: json.RawMessage(`{"window":"2026-12-04"}`),
	}
}

func TestEnqueueRequestValidation(t *testing.T) {
	request := validRequest()
	if err := request.Validate(); err != nil {
		t.Fatalf("valid request rejected: %v", err)
	}
	request.MaxAttempts = 4
	if !errors.Is(request.Validate(), ErrInvalid) {
		t.Fatal("more than three attempts accepted")
	}
	request = validRequest()
	request.Partitions = []string{"same", "same"}
	if !errors.Is(request.Validate(), ErrInvalid) {
		t.Fatal("duplicate partitions accepted")
	}
	request = validRequest()
	request.Coverage = json.RawMessage(`[]`)
	if !errors.Is(request.Validate(), ErrInvalid) {
		t.Fatal("non-object coverage accepted")
	}
	request = validRequest()
	request.TenantID = "not-a-uuid"
	if !errors.Is(request.Validate(), ErrInvalid) {
		t.Fatal("invalid tenant id accepted")
	}
	request = validRequest()
	request.TenantID = "018f47c4-8ba1-7cc0-8f75-a00000000001"
	if err := request.Validate(); err != nil {
		t.Fatalf("valid UUIDv7 tenant id rejected: %v", err)
	}
}

func TestRunKeyIdempotencyFingerprintIsStableAndDetectsMismatch(t *testing.T) {
	request := validRequest()
	first, err := RequestHash(request)
	if err != nil {
		t.Fatal(err)
	}
	request.Partitions[0], request.Partitions[1] = request.Partitions[1], request.Partitions[0]
	second, err := RequestHash(request)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatal("partition ordering changed the idempotency fingerprint")
	}
	request.Priority++
	third, err := RequestHash(request)
	if err != nil {
		t.Fatal(err)
	}
	if first == third {
		t.Fatal("different run requests shared an idempotency fingerprint")
	}
}

func TestAttemptRetryPolicy(t *testing.T) {
	for _, status := range []int{408, 425, 429, 500, 503} {
		if !(AttemptError{HTTPStatus: status}).Retryable() {
			t.Errorf("HTTP %d should retry", status)
		}
	}
	for _, status := range []int{0, 400, 401, 403, 404} {
		if (AttemptError{HTTPStatus: status}).Retryable() {
			t.Errorf("HTTP %d should fail permanently", status)
		}
	}
}

func TestBackoffIsBoundedJitteredAndHonorsRetryAfter(t *testing.T) {
	first := Backoff("run", "page:1", 1, 0)
	if first < 800*time.Millisecond || first > 1200*time.Millisecond {
		t.Fatalf("first retry delay out of bounds: %s", first)
	}
	if again := Backoff("run", "page:1", 1, 0); again != first {
		t.Fatalf("backoff must be stable for an attempt: %s != %s", first, again)
	}
	if honored := Backoff("run", "page:1", 1, 8*time.Second); honored != 8*time.Second {
		t.Fatalf("Retry-After was not honored: %s", honored)
	}
	if capped := Backoff("run", "page:1", 2, 48*time.Hour); capped != 24*time.Hour {
		t.Fatalf("Retry-After exceeded the maximum: %s", capped)
	}
}

func TestCountsValidationAndAddition(t *testing.T) {
	left := Counts{Input: 10, Accepted: 8, Rejected: 1, Ignored: 1, Duplicate: 2, Published: 7}
	right := Counts{Input: 3, Accepted: 3, Published: 3}
	if got := left.Add(right); got != (Counts{Input: 13, Accepted: 11, Rejected: 1, Ignored: 1, Duplicate: 2, Published: 10}) {
		t.Fatalf("counts aggregation = %+v", got)
	}
	if err := (Counts{Accepted: -1}).Validate(); !errors.Is(err, ErrInvalid) {
		t.Fatal("negative count accepted")
	}
	if err := (Counts{Accepted: 1, Published: 2}).Validate(); !errors.Is(err, ErrInvalid) {
		t.Fatal("published count greater than accepted accepted")
	}
}
