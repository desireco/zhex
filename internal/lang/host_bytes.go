package lang

import (
	"zhex/internal/zhexrt"
)

func (r *runtime) bytesBufferBuiltin(x *expression, args []value) (value, error) {
	switch x.text {
	case "bytes.empty":
		return value{}, nil
	case "bytes.from-list":
		items := make([]zhexrt.Int, len(args[0].asList().items))
		for i, item := range args[0].asList().items {
			items[i] = item.number
		}
		res := zhexrt.BytesFromList(rtPos(x.pos), &zhexrt.List[zhexrt.Int]{Items: items})
		if res.Err != nil {
			return resultVal(&inputResult{err: fromRT(res.Err)}), nil
		}
		return resultVal(&inputResult{value: bytesVal(zhexrt.BytesData(res.Value))}), nil
	case "bytes.to-list":
		list, err := rtFail(func() *zhexrt.List[zhexrt.Int] {
			return zhexrt.BytesToList(rtPos(x.pos), zhexrt.BytesFromBytes(args[0].asBytes()))
		})
		if err != nil {
			return value{}, err
		}
		items := make([]value, len(list.Items))
		for i, n := range list.Items {
			items[i] = value{number: n}
		}
		return listVal(&listValue{items: items}), nil
	case "bytes.slice":
		sliced := zhexrt.BytesSlice(zhexrt.BytesFromBytes(args[0].asBytes()), args[1].number, args[2].number)
		return bytesVal(zhexrt.BytesData(sliced)), nil
	case "bytes.concat":
		chunks := make([]zhexrt.Bytes, len(args[0].asList().items))
		for i, item := range args[0].asList().items {
			chunks[i] = zhexrt.BytesFromBytes(item.asBytes())
		}
		res := zhexrt.BytesConcat(rtPos(x.pos), &zhexrt.List[zhexrt.Bytes]{Items: chunks})
		if res.Err != nil {
			return resultVal(&inputResult{err: fromRT(res.Err)}), nil
		}
		return resultVal(&inputResult{value: bytesVal(zhexrt.BytesData(res.Value))}), nil
	case "bytes.from-utf8":
		data, err := rtFail(func() zhexrt.Bytes {
			return zhexrt.BytesFromUTF8(rtPos(x.pos), args[0].text)
		})
		if err != nil {
			return value{}, err
		}
		return bytesVal(zhexrt.BytesData(data)), nil
	case "bytes.to-utf8":
		res := zhexrt.BytesToUTF8(rtPos(x.pos), zhexrt.BytesFromBytes(args[0].asBytes()))
		if res.Err != nil {
			return resultVal(&inputResult{err: fromRT(res.Err)}), nil
		}
		return resultVal(&inputResult{value: value{text: res.Value}}), nil
	case "bytes.to-utf8-lossy":
		return value{text: zhexrt.BytesToUTF8Lossy(zhexrt.BytesFromBytes(args[0].asBytes()))}, nil
	// encoding, hash, and random words (#336)
	case "encoding.base64-encode":
		return value{text: zhexrt.Base64Encode(zhexrt.BytesFromBytes(args[0].asBytes()))}, nil
	case "encoding.base64-decode":
		return rtBytesResult(zhexrt.Base64Decode(rtPos(x.pos), args[0].text)), nil
	case "encoding.base64url-encode":
		return value{text: zhexrt.Base64URLEncode(zhexrt.BytesFromBytes(args[0].asBytes()))}, nil
	case "encoding.base64url-decode":
		return rtBytesResult(zhexrt.Base64URLDecode(rtPos(x.pos), args[0].text)), nil
	case "encoding.hex-encode":
		return value{text: zhexrt.HexEncode(zhexrt.BytesFromBytes(args[0].asBytes()))}, nil
	case "encoding.hex-decode":
		return rtBytesResult(zhexrt.HexDecode(rtPos(x.pos), args[0].text)), nil
	case "encoding.url-encode":
		return value{text: zhexrt.URLEncode(args[0].text)}, nil
	case "encoding.url-decode":
		return rtStringResult(zhexrt.URLDecode(rtPos(x.pos), args[0].text)), nil
	case "encoding.form-encode":
		return value{text: zhexrt.FormEncode(args[0].text)}, nil
	case "encoding.form-decode":
		return rtStringResult(zhexrt.FormDecode(rtPos(x.pos), args[0].text)), nil
	case "hash.sha256":
		return bytesVal(zhexrt.BytesData(zhexrt.SHA256(zhexrt.BytesFromBytes(args[0].asBytes())))), nil
	case "hash.hmac-sha256":
		return bytesVal(zhexrt.BytesData(zhexrt.HMACSHA256(zhexrt.BytesFromBytes(args[0].asBytes()), zhexrt.BytesFromBytes(args[1].asBytes())))), nil
	case "random.secure-bytes":
		return rtBytesResult(zhexrt.SecureBytes(rtPos(x.pos), args[0].number)), nil
	case "random.secure-int":
		res := zhexrt.SecureInt(rtPos(x.pos), args[0].number, args[1].number)
		if res.Err != nil {
			return resultVal(&inputResult{err: fromRT(res.Err)}), nil
		}
		return resultVal(&inputResult{value: value{number: res.Value}}), nil
	case "random.uuid":
		return rtStringResult(zhexrt.UUID(rtPos(x.pos))), nil

	// buffer words (#342): one byte-backed zhexrt.Buffer shared with the
	// native target; the receiver comes back from every mutation word.
	case "buffer.append-bytes":
		data := zhexrt.BytesFromBytes(args[1].asBytes())
		return r.bufferMutation(x, args[0], func(b *zhexrt.Buffer) *zhexrt.Buffer {
			return zhexrt.BufferAppendBytes(rtPos(x.pos), b, data)
		})
	case "buffer.clear":
		return r.bufferMutation(x, args[0], zhexrt.BufferClear)
	case "buffer.line-count":
		count, err := rtFail(func() zhexrt.Int {
			return zhexrt.BufferLineCount(rtPos(x.pos), &args[0].asBuffer().Buffer)
		})
		if err != nil {
			return value{}, err
		}
		return value{number: count}, nil
	case "buffer.byte-length":
		return value{number: zhexrt.BufferByteLength(&args[0].asBuffer().Buffer)}, nil
	case "buffer.to-bytes":
		return bytesVal(zhexrt.BytesData(zhexrt.BufferToBytes(&args[0].asBuffer().Buffer))), nil
	case "buffer.to-text-lossy":
		return value{text: zhexrt.BufferToTextLossy(&args[0].asBuffer().Buffer)}, nil
	case "buffer.line":
		res := zhexrt.BufferLine(rtPos(x.pos), &args[0].asBuffer().Buffer, args[1].number)
		if res.Err != nil {
			return resultVal(&inputResult{err: fromRT(res.Err)}), nil
		}
		return resultVal(&inputResult{value: value{text: res.Value}}), nil
	case "buffer.set-line":
		res := zhexrt.BufferSetLine(rtPos(x.pos), &args[0].asBuffer().Buffer, args[1].number, args[2].text)
		if res.Err != nil {
			return resultVal(&inputResult{err: fromRT(res.Err)}), nil
		}
		return resultVal(&inputResult{value: args[0]}), nil
	}
	return value{}, errorAt(x.pos, CodeUnsupportedCode, "unknown built-in operation %q", x.text)
}

// bufferMutation runs one zhexrt Buffer mutation for a buffer.* word: the
// receiver is the call's value, and a cap failure surfaces through rtFail
// as the interpreter's runtime diagnostic with the word as its operation.
func (r *runtime) bufferMutation(x *expression, receiver value, mutate func(*zhexrt.Buffer) *zhexrt.Buffer) (value, error) {
	if _, err := rtFail(func() *zhexrt.Buffer { return mutate(&receiver.asBuffer().Buffer) }); err != nil {
		return value{}, err
	}
	return receiver, nil
}
