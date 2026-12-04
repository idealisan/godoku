package web

// noNSorNS returns the last segment of a page id (PHP noNSorNS()).
func noNSorNS(id string) string {
	if i := len(id) - 1; i >= 0 {
		for i >= 0 && id[i] != ':' {
			i--
		}
		return id[i+1:]
	}
	return id
}

// getNS returns the namespace of a page id (PHP getNS()).
func getNS(id string) string {
	for i := len(id) - 1; i >= 0; i-- {
		if id[i] == ':' {
			return id[:i]
		}
	}
	return ""
}
