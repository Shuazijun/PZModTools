//go:build !windows

package uilang

func detectOSLang() Lang {
	return EN
}
