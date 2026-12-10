package app

import (
	"fmt"
	"sort"
)

const MaxAmount int64 = 9000000000000

type Allocation struct {
	UserID string `json:"user_id"`
	Amount int64  `json:"amount_minor"`
}

// EqualSplit allocates leftover cents in sorted user-ID order, independent of UI order.
func EqualSplit(amount int64, users []string) ([]Allocation, error) {
	if amount <= 0 || amount > MaxAmount || len(users) == 0 || len(users) > 100 || amount < int64(len(users)) {
		return nil, fmt.Errorf("invalid amount or participant count")
	}
	ids := append([]string(nil), users...)
	sort.Strings(ids)
	rows := make([]Allocation, len(ids))
	for i, id := range ids {
		if !validID(id) || (i > 0 && id == ids[i-1]) {
			return nil, fmt.Errorf("invalid or repeated participant")
		}
		value := amount / int64(len(ids))
		if int64(i) < amount%int64(len(ids)) {
			value++
		}
		rows[i] = Allocation{UserID: id, Amount: value}
	}
	return rows, nil
}
