package supervision

// listPage is the page size the board reads its lists with.
const listPage = 500

// allPages reads a list page by page until it has every row, so a big
// system's queues, ring groups, park slots or trunks are never cut off at
// the first page (#874).
func allPages[T any](list func(limit, offset int) ([]T, int, error)) ([]T, error) {
	var out []T
	for {
		page, total, err := list(listPage, len(out))
		if err != nil {
			return nil, err
		}
		out = append(out, page...)
		if len(page) < listPage || len(out) >= total {
			return out, nil
		}
	}
}
