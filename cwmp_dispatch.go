package main

/*
#include "libtrModern/codec.h"
#include <string.h>
*/
import "C"
import (
	"net/http"
	"unsafe"
)

// handleCWMP answers non-Inform RPCs and delivers queued RPCs on Inform.
// Returns true when the response has been written.
func handleCWMP(w http.ResponseWriter, msg *C.trm_message_t, device string) bool {
	names := make([]string, 0, int(msg.name_count))
	for i := 0; i < int(msg.name_count); i++ {
		names = append(names, C.GoStringN(msg.names[i], C.int(msg.name_lens[i])))
	}
	values := make([]string, 0, int(msg.value_count))
	for i := 0; i < int(msg.value_count); i++ {
		values = append(values, C.GoStringN(msg.values[i], C.int(msg.value_lens[i])))
	}
	write := func(body string) bool {
		w.Header().Set("Content-Type", "text/xml; charset=utf-8")
		_, _ = w.Write([]byte(body))
		return true
	}
	switch int(msg.rpc) {
	case 1: // Inform: apply profile, deliver next queued RPC if any
		applyProfile(device)
		if rpc, payload, ok := store.NextQueued(device); ok {
			if env, err := buildRPCEnvelope(device, rpc, payload); err == nil {
				return write(env)
			}
		}
		return false // default InformResponse
	case 3: // GetParameterValues
		return write(getValuesResponse(device, store.ModelValues(device, names)))
	case 5: // SetParameterValues
		for i, n := range names {
			v := ""
			if i < len(values) {
				v = values[i]
			}
			store.SetModelValue(device, n, v)
		}
		return write(envelope(device,
			`<cwmp:SetParameterValuesResponse><Status>0</Status></cwmp:SetParameterValuesResponse>`))
	case 4, 6, 13: // responses / TransferComplete: acknowledge, empty reply
		w.WriteHeader(http.StatusNoContent)
		return true
	}
	_ = unsafe.Pointer(nil)
	return false
}
