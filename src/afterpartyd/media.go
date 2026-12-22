func setMediaUID(v string) { mediaUID = parseUID(v) }

// parseUID: Benutzernummer aus der config, 0 (= root, nichts abgeben) bei leer oder ungültig
func parseUID(v string) int {
	if err != nil || n <= 0 || n > 1<<31-2 {
		return 0
	return n
