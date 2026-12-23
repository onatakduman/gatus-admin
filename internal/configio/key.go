package configio

import "strings"

var keyReplacer = strings.NewReplacer("/", "-", "_", "-", ".", "-", ",", "-", " ", "-", "#", "-", "+", "-", "&", "-")

// EndpointKey builds the key Gatus identifies an endpoint by. Two endpoints with
// the same key keep Gatus from starting, even if their names differ in case or
// punctuation. Mirrors ConvertGroupAndNameToKey in Gatus.
func EndpointKey(group, name string) string {
	return sanitizeKey(group) + "_" + sanitizeKey(name)
}

func sanitizeKey(s string) string {
	return keyReplacer.Replace(strings.TrimSpace(strings.ToLower(s)))
}
