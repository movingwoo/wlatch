package passkey

// Entries belong to both the token lookup and this min-heap. Removing a
// finished ceremony also frees its expiry entry immediately.
type pendingCeremony struct {
	Ceremony
	id    string
	index int
}

type expiryQueue []*pendingCeremony

func (q expiryQueue) Len() int { return len(q) }
func (q expiryQueue) Less(i, j int) bool {
	return q[i].data.Expires.Before(q[j].data.Expires)
}
func (q expiryQueue) Swap(i, j int) {
	q[i], q[j] = q[j], q[i]
	q[i].index, q[j].index = i, j
}
func (q *expiryQueue) Push(value any) {
	entry := value.(*pendingCeremony)
	entry.index = len(*q)
	*q = append(*q, entry)
}
func (q *expiryQueue) Pop() any {
	last := len(*q) - 1
	entry := (*q)[last]
	(*q)[last] = nil
	*q = (*q)[:last]
	return entry
}
