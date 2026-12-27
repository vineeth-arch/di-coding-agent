package subprocess

// A job object already ends an agent's whole tree with the backend.
func processes() []Process { return nil }

func exists(int) bool { return false }

func signal(int, bool) {}
