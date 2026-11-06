package discovery

import "sort"

const MaxMatchingPages = 500

type PageRange struct {
	First int `json:"first"`
	Last  int `json:"last"`
}

type PageCoverage struct {
	Ranges    []PageRange `json:"ranges"`
	Truncated bool        `json:"truncated"`
}

// SummarizeMatchingPages accepts page numbers only from shown, currently
// authorized passages. It does not derive pages from the document's total
// length, infer a page 1, or fill gaps in a nonconsecutive span.
func SummarizeMatchingPages(passages [][]int) (PageCoverage, error) {
	set := map[int]bool{}
	for _, pages := range passages {
		for _, number := range pages {
			if number < 1 {
				return PageCoverage{}, ErrInvalidScoreInput
			}
			set[number] = true
		}
	}
	ordered := make([]int, 0, len(set))
	for number := range set {
		ordered = append(ordered, number)
	}
	sort.Ints(ordered)
	result := PageCoverage{Ranges: []PageRange{}, Truncated: len(ordered) > MaxMatchingPages}
	if result.Truncated {
		ordered = ordered[:MaxMatchingPages]
	}
	for _, number := range ordered {
		if len(result.Ranges) > 0 && result.Ranges[len(result.Ranges)-1].Last+1 == number {
			result.Ranges[len(result.Ranges)-1].Last = number
		} else {
			result.Ranges = append(result.Ranges, PageRange{First: number, Last: number})
		}
	}
	return result, nil
}
