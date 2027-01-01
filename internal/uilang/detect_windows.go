//go:build windows

package uilang

import "golang.org/x/sys/windows"

var procGetUserDefaultUILanguage = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetUserDefaultUILanguage")

func detectOSLang() Lang {
	r1, _, _ := procGetUserDefaultUILanguage.Call()
	primaryLangID := uint16(r1) & 0x03ff
	if primaryLangID == 0x04 { // LANG_CHINESE
		return ZH
	}
	return EN
}
