package pluginconfig

// RequiresRootOwnershipForTest exposes requiresRootOwnership for external tests.
func RequiresRootOwnershipForTest(path string) bool {
	return requiresRootOwnership(path)
}
