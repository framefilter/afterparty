	srv.TLSConfig, srv.ErrorLog = cfg, tlsErrorLog()
	go srv.Serve(tls.NewListener(secure, cfg))
