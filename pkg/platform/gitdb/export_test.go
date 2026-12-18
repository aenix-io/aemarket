package gitdb

// LooseObjects counts the loose objects of a clone directory: for tests.
func LooseObjects(dir string) int {
	h, _ := looseObjects(dir)
	return len(h)
}
