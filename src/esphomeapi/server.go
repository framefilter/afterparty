		s.logf("ESPHome API: connection from %s refused (not Home Assistant)", nc.RemoteAddr())
		s.logf("ESPHome API: handshake with %s failed (%v)", nc.RemoteAddr(), err)
			s.logf("ESPHome API: error with %s: %v", nc.RemoteAddr(), r)
			s.logf("ESPHome API: invalid message %d from %s", typ, nc.RemoteAddr())
