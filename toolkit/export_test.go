package toolkit

func SetOpening(hook func(path string)) (restore func()) {
	before := opening
	opening = hook
	return func() { opening = before }
}
