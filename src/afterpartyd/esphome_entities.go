			r := orZero(s.a.wifiFn).RSSI
			t := orZero(s.a.sysFn).TempC
	return &esphomeapi.SwitchStateResponse{Key: esphomeKey("bluetooth_pairing"), State: orZero(s.a.btFn).Open}
