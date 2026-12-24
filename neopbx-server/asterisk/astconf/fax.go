package astconf

// Fax is the dialplan the call engine uses for fax. Receiving and sending
// a fax are the dialplan applications ReceiveFAX and SendFAX of res_fax,
// which ARI cannot run, so the engine sends the call into a helper context
// with the settings in channel variables, and the context hands the call
// back with the result (docs/fax.md):
//
//	FaxReceiveContext  ReceiveFAX(${NPBX_FAX_FILE},${NPBX_FAX_OPTIONS})
//	FaxSendContext     SendFAX(${NPBX_FAX_FILE},${NPBX_FAX_OPTIONS})
//
// Both apply FAXOPT(ecm), modem, minrate, maxrate, localstationid and
// headerinfo from the variables below, copy the result into the FaxResult variables
// (also from a hangup handler, so a call that ends during the fax still
// sets them) and return into Stasis with the argument FaxDoneArg.
//
// TrunkContext also gets the extension "fax": fax detection
// (FAXOPT(faxdetect), set by the engine on a call it answered) jumps there
// when it hears a fax machine's calling tone, and the extension hands the
// call back to the engine with the argument FaxDetectedArg.
type Fax struct {
	// Enabled writes the helper contexts and the "fax" extension.
	Enabled bool
}

// The names of fax's dialplan and channel variables.
const (
	FaxReceiveContext = "neopbx-fax-receive"
	FaxSendContext    = "neopbx-fax-send"
	FaxResultContext  = "neopbx-fax-result"
	// FaxDetectExtension is the extension fax detection jumps to in the
	// channel's context.
	FaxDetectExtension = "fax"
	// FaxDoneArg and FaxDetectedArg are the Stasis arguments a call returns
	// with after a fax and after fax detection.
	FaxDoneArg     = "fax-done"
	FaxDetectedArg = "fax-detected"

	// The settings the engine sets before it sends a call to a helper.
	FaxVarFile      = "NPBX_FAX_FILE"
	FaxVarOptions   = "NPBX_FAX_OPTIONS"
	FaxVarECM       = "NPBX_FAX_ECM"
	FaxVarModems    = "NPBX_FAX_MODEMS"
	FaxVarMinRate   = "NPBX_FAX_MINRATE"
	FaxVarMaxRate   = "NPBX_FAX_MAXRATE"
	FaxVarStationID = "NPBX_FAX_STATIONID"
	FaxVarHeader    = "NPBX_FAX_HEADER"

	// The result the helpers set.
	FaxVarStatus   = "NPBX_FAX_STATUS"
	FaxVarError    = "NPBX_FAX_ERROR"
	FaxVarPages    = "NPBX_FAX_PAGES"
	FaxVarRate     = "NPBX_FAX_RATE"
	FaxVarRemoteID = "NPBX_FAX_REMOTE"
	FaxVarECMUsed  = "NPBX_FAX_ECM_USED"
	FaxVarMode     = "NPBX_FAX_MODE"
	// FaxVarDBKey names a sent fax's key in FaxDBFamily: the result helper
	// writes the result there too, so the server reads it after its own
	// restart (#1554). Empty for a received fax.
	FaxVarDBKey = "NPBX_FAX_DB_KEY"
)

// FaxResultVars are the variables a helper sets with the result, in the
// order it sets them.
var FaxResultVars = []string{FaxVarStatus, FaxVarError, FaxVarPages, FaxVarRate, FaxVarRemoteID, FaxVarECMUsed, FaxVarMode}

func renderFax(w *confWriter, cfg Config) {
	if !cfg.Fax.Enabled {
		return
	}
	helper := func(context, app, what string) {
		w.section(context, "The call engine sends a call here to "+what+": the settings come in NPBX_FAX_",
			"variables, the result goes into NPBX_FAX_ variables, and the call returns to the engine.")
		w.dialplan("exten => s,1,Set(FAXOPT(ecm)=${" + FaxVarECM + "})")
		// The speed: Asterisk checks minrate and maxrate against the modems
		// and hands the fax engine only the modems
		w.dialplan(" same => n,Set(FAXOPT(modem)=${" + FaxVarModems + "})")
		w.dialplan(" same => n,Set(FAXOPT(minrate)=${" + FaxVarMinRate + "})")
		w.dialplan(" same => n,Set(FAXOPT(maxrate)=${" + FaxVarMaxRate + "})")
		w.dialplan(" same => n,Set(FAXOPT(localstationid)=${" + FaxVarStationID + "})")
		w.dialplan(" same => n,Set(FAXOPT(headerinfo)=${" + FaxVarHeader + "})")
		w.dialplan(" same => n,Set(CHANNEL(hangup_handler_push)=" + FaxResultContext + ",s,1)")
		w.dialplan(" same => n," + app + "(${" + FaxVarFile + "},${" + FaxVarOptions + "})")
		w.dialplan(" same => n,Gosub(" + FaxResultContext + ",s,1)")
		w.dialplan(" same => n,Stasis(" + ARIApplication + "," + FaxDoneArg + ")")
		w.dialplan(" same => n,Hangup()")
	}
	helper(FaxReceiveContext, "ReceiveFAX", "receive a fax")
	helper(FaxSendContext, "SendFAX", "send a fax")
	w.section(FaxResultContext, "The result of a fax, copied where the engine reads it. It also runs as the",
		"hangup handler, so a call that ends during the fax still has it.")
	w.dialplan("exten => s,1,Set(" + FaxVarStatus + "=${FAXOPT(status)})")
	w.dialplan(" same => n,Set(" + FaxVarError + "=${FAXOPT(error)})")
	w.dialplan(" same => n,Set(" + FaxVarPages + "=${FAXOPT(pages)})")
	w.dialplan(" same => n,Set(" + FaxVarRate + "=${FAXOPT(rate)})")
	w.dialplan(" same => n,Set(" + FaxVarRemoteID + "=${FAXOPT(remotestationid)})")
	w.dialplan(" same => n,Set(" + FaxVarECMUsed + "=${FAXOPT(ecm)})")
	w.dialplan(" same => n,Set(" + FaxVarMode + "=${FAXMODE})")
	// A sent fax's result also goes into AstDB, as FaxDBValue reads it:
	// the time, then the words of res_fax, the remote station last
	w.dialplan(` same => n,GotoIf($["${` + FaxVarDBKey + `}" = ""]?done)`)
	w.dialplan(" same => n,Set(DB(" + FaxDBFamily + "/${" + FaxVarDBKey + "})=${EPOCH}|${FAXOPT(status)}|${FAXOPT(error)}|${FAXOPT(pages)}|${FAXOPT(rate)}|${FAXOPT(ecm)}|${FAXMODE}|${FILTER(0-9A-Za-z" + filterChars(" +._-") + ",${FAXOPT(remotestationid)})})")
	w.dialplan(" same => n(done),Return()")
}

// faxDetectEntry is the extension of TrunkContext fax detection jumps to.
func faxDetectEntry(w *confWriter, cfg Config) {
	if !cfg.Fax.Enabled {
		return
	}
	w.dialplan("exten => " + FaxDetectExtension + ",1,Stasis(" + ARIApplication + "," + FaxDetectedArg + ")")
	w.dialplan(" same => n,Hangup()")
}

// FaxDBFamily is the AstDB family of sent faxes' results (#1554).
const FaxDBFamily = "neopbx-fax"
