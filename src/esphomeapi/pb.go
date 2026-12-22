var errPB = errors.New("protobuf: invalid message")
			panic("esphomeapi: invalid pb tag on " + t.Name() + "." + t.Field(i).Name)
