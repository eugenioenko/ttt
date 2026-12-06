package ui

func advanceFind(current, steps, count int, done bool) (int, int) {
	if count == 0 {
		if done {
			return 0, 0
		}
		return current, steps
	}
	target := current + steps
	if done {
		return ((target % count) + count) % count, 0
	}
	if target >= 0 && target < count {
		return target, 0
	}
	if target < 0 || current >= count {
		return current, steps
	}
	return count - 1, target - (count - 1)
}
