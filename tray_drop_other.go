//go:build !darwin

package main

func registerTrayDrop(string, func(bool), func([]string)) (func(), error) { return nil, nil }
