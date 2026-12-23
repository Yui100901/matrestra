package api

// Path keeps HTTP adapters on the same routes as the generated client.
// An unknown name is a programmer error discovered when mounting the host.
func Path(name string) string {
	for _, e := range Endpoints {
		if e.Name == name {
			return e.Path
		}
	}
	panic("unregistered endpoint " + name)
}
