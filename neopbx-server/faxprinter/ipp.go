// Package faxprinter is the printer "NeoPBX Fax" of the desktop app
// (docs/desktop-fax.md): an IPP Everywhere printer on the loopback address
// that takes print jobs of the person who runs it, turns them into fax
// pages and hands them to whatever app shell is running over a local
// channel of its own. It also puts the printer into the system and takes
// it out again (CUPS on Linux and macOS, Windows' IPP class driver). The
// program is cmd/neopbx-fax-printer; it needs neither Electron nor Node, so
// a native desktop app can take the window over and keep the printer.
package faxprinter

import "github.com/neodeskapp/neopbx/neopbx-server/ipp"

// The messages are package ipp's, which the server prints with too.
type (
	Resolution = ipp.Resolution
	Range      = ipp.Range
	Attr       = ipp.Attr
	Group      = ipp.Group
	Message    = ipp.Message
)

var (
	ErrParse = ipp.ErrParse
	Decode   = ipp.Decode
	Encode   = ipp.Encode
	toInt32  = ipp.ToInt32
)

const (
	tagOperation        = ipp.TagOperation
	tagJob              = ipp.TagJob
	tagEnd              = ipp.TagEnd
	tagPrinter          = ipp.TagPrinter
	tagUnsupported      = ipp.TagUnsupported
	tagUnsupportedValue = ipp.TagUnsupportedValue
	tagUnknown          = ipp.TagUnknown
	tagNoValue          = ipp.TagNoValue
	tagInteger          = ipp.TagInteger
	tagBoolean          = ipp.TagBoolean
	tagEnum             = ipp.TagEnum
	tagOctetString      = ipp.TagOctetString
	tagDateTime         = ipp.TagDateTime
	tagResolution       = ipp.TagResolution
	tagRange            = ipp.TagRange
	tagBegCollection    = ipp.TagBegCollection
	tagTextWithLanguage = ipp.TagTextWithLanguage
	tagText             = ipp.TagText
	tagNameWithLanguage = ipp.TagNameWithLanguage
	tagName             = ipp.TagName
	tagEndCollection    = ipp.TagEndCollection
	tagKeyword          = ipp.TagKeyword
	tagURI              = ipp.TagURI
	tagURIScheme        = ipp.TagURIScheme
	tagCharset          = ipp.TagCharset
	tagLanguage         = ipp.TagLanguage
	tagMimeType         = ipp.TagMimeType
	tagMemberName       = ipp.TagMemberName
)

var (
	aInt     = ipp.AInt
	aEnum    = ipp.AEnum
	aBool    = ipp.ABool
	aKw      = ipp.AKw
	aText    = ipp.AText
	aName    = ipp.AName
	aURI     = ipp.AURI
	aScheme  = ipp.AScheme
	aCharset = ipp.ACharset
	aLang    = ipp.ALang
	aMime    = ipp.AMime
	aOctets  = ipp.AOctets
	aDate    = ipp.ADate
	aRes     = ipp.ARes
	aRange   = ipp.ARange
	aCol     = ipp.ACol
	aNoValue = ipp.ANoValue
	aUnknown = ipp.AUnknown
)
