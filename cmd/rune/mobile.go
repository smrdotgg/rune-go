package main

import "errors"

func (b *bundle) android() (string, error) { return "", errors.New("not yet") }
func (b *bundle) ios() (string, error)     { return "", errors.New("not yet") }
