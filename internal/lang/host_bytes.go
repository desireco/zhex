package lang

import (
	"zhex/internal/zhexrt"
)

func (r *runtime) bytesBufferBuiltin(x *expression, args []value) (value, error) {
	switch x.text {
	case "bytes.empty":
		return value{}, nil
	case "bytes.from-list":
		items := make([]zhexrt.Int, len(args[0].list.items))
		for i, item := range args[0].list.items {
			items[i] = item.number
		}
		res := zhexrt.BytesFromList(rtPos(x.pos), &zhexrt.List[zhexrt.Int]{Items: items})
		if res.Err != nil {
			return value{result: &inputResult{err: fromRT(res.Err)}}, nil
		}
		return value{result: &inputResult{value: value{data: zhexrt.BytesData(res.Value)}}}, nil
	case "bytes.to-list":
		list, err := rtFail(func() *zhexrt.List[zhexrt.Int] {
			return zhexrt.BytesToList(rtPos(x.pos), zhexrt.BytesFromBytes(args[0].data))
		})
		if err != nil {
			return value{}, err
		}
		items := make([]value, len(list.Items))
		for i, n := range list.Items {
			items[i] = value{number: n}
		}
		return value{list: &listValue{items: items}}, nil
	case "bytes.length":
		return value{number: zhexrt.BytesLength(zhexrt.BytesFromBytes(args[0].data))}, nil
	case "bytes.at":
		res := zhexrt.BytesAt(rtPos(x.pos), zhexrt.BytesFromBytes(args[0].data), args[1].number)
		if res.Err != nil {
			return value{result: &inputResult{err: fromRT(res.Err)}}, nil
		}
		return value{result: &inputResult{value: value{number: res.Value}}}, nil
	case "bytes.slice":
		sliced := zhexrt.BytesSlice(zhexrt.BytesFromBytes(args[0].data), args[1].number, args[2].number)
		return value{data: zhexrt.BytesData(sliced)}, nil
	case "bytes.concat":
		chunks := make([]zhexrt.Bytes, len(args[0].list.items))
		for i, item := range args[0].list.items {
			chunks[i] = zhexrt.BytesFromBytes(item.data)
		}
		res := zhexrt.BytesConcat(rtPos(x.pos), &zhexrt.List[zhexrt.Bytes]{Items: chunks})
		if res.Err != nil {
			return value{result: &inputResult{err: fromRT(res.Err)}}, nil
		}
		return value{result: &inputResult{value: value{data: zhexrt.BytesData(res.Value)}}}, nil
	case "bytes.from-utf8":
		data, err := rtFail(func() zhexrt.Bytes {
			return zhexrt.BytesFromUTF8(rtPos(x.pos), args[0].text)
		})
		if err != nil {
			return value{}, err
		}
		return value{data: zhexrt.BytesData(data)}, nil
	case "bytes.to-utf8":
		res := zhexrt.BytesToUTF8(rtPos(x.pos), zhexrt.BytesFromBytes(args[0].data))
		if res.Err != nil {
			return value{result: &inputResult{err: fromRT(res.Err)}}, nil
		}
		return value{result: &inputResult{value: value{text: res.Value}}}, nil
	case "bytes.to-utf8-lossy":
		return value{text: zhexrt.BytesToUTF8Lossy(zhexrt.BytesFromBytes(args[0].data))}, nil
	// encoding, hash, and random words (#336)
	case "encoding.base64-encode":
		return value{text: zhexrt.Base64Encode(zhexrt.BytesFromBytes(args[0].data))}, nil
	case "encoding.base64-decode":
		return rtBytesResult(zhexrt.Base64Decode(rtPos(x.pos), args[0].text)), nil
	case "encoding.base64url-encode":
		return value{text: zhexrt.Base64URLEncode(zhexrt.BytesFromBytes(args[0].data))}, nil
	case "encoding.base64url-decode":
		return rtBytesResult(zhexrt.Base64URLDecode(rtPos(x.pos), args[0].text)), nil
	case "encoding.hex-encode":
		return value{text: zhexrt.HexEncode(zhexrt.BytesFromBytes(args[0].data))}, nil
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
		return value{data: zhexrt.BytesData(zhexrt.SHA256(zhexrt.BytesFromBytes(args[0].data)))}, nil
	case "hash.hmac-sha256":
		return value{data: zhexrt.BytesData(zhexrt.HMACSHA256(zhexrt.BytesFromBytes(args[0].data), zhexrt.BytesFromBytes(args[1].data)))}, nil
	case "random.secure-bytes":
		return rtBytesResult(zhexrt.SecureBytes(rtPos(x.pos), args[0].number)), nil
	case "random.secure-int":
		res := zhexrt.SecureInt(rtPos(x.pos), args[0].number, args[1].number)
		if res.Err != nil {
			return value{result: &inputResult{err: fromRT(res.Err)}}, nil
		}
		return value{result: &inputResult{value: value{number: res.Value}}}, nil
	case "random.uuid":
		return rtStringResult(zhexrt.UUID(rtPos(x.pos))), nil

	// buffer words (#342): one byte-backed zhexrt.Buffer shared with the
	// native target; the receiver comes back from every mutation word.
	case "buffer.new":
		return value{buffer: &bufferValue{}}, nil
	case "buffer.add-line":
		return r.bufferMutation(x, args[0], func(b *zhexrt.Buffer) *zhexrt.Buffer {
			return zhexrt.BufferAddLine(rtPos(x.pos), b, args[1].text)
		})
	case "buffer.append":
		return r.bufferMutation(x, args[0], func(b *zhexrt.Buffer) *zhexrt.Buffer {
			return zhexrt.BufferAppend(rtPos(x.pos), b, args[1].text)
		})
	case "buffer.append-bytes":
		data := zhexrt.BytesFromBytes(args[1].data)
		return r.bufferMutation(x, args[0], func(b *zhexrt.Buffer) *zhexrt.Buffer {
			return zhexrt.BufferAppendBytes(rtPos(x.pos), b, data)
		})
	case "buffer.clear":
		return r.bufferMutation(x, args[0], zhexrt.BufferClear)
	case "buffer.line-count":
		count, err := rtFail(func() zhexrt.Int {
			return zhexrt.BufferLineCount(rtPos(x.pos), &args[0].buffer.Buffer)
		})
		if err != nil {
			return value{}, err
		}
		return value{number: count}, nil
	case "buffer.byte-length":
		return value{number: zhexrt.BufferByteLength(&args[0].buffer.Buffer)}, nil
	case "buffer.to-bytes":
		return value{data: zhexrt.BytesData(zhexrt.BufferToBytes(&args[0].buffer.Buffer))}, nil
	case "buffer.to-text-lossy":
		return value{text: zhexrt.BufferToTextLossy(&args[0].buffer.Buffer)}, nil
	case "buffer.line":
		res := zhexrt.BufferLine(rtPos(x.pos), &args[0].buffer.Buffer, args[1].number)
		if res.Err != nil {
			return value{result: &inputResult{err: fromRT(res.Err)}}, nil
		}
		return value{result: &inputResult{value: value{text: res.Value}}}, nil
	case "buffer.set-line":
		res := zhexrt.BufferSetLine(rtPos(x.pos), &args[0].buffer.Buffer, args[1].number, args[2].text)
		if res.Err != nil {
			return value{result: &inputResult{err: fromRT(res.Err)}}, nil
		}
		return value{result: &inputResult{value: args[0]}}, nil
	case "buffer.to-text":
		res := zhexrt.BufferToText(rtPos(x.pos), &args[0].buffer.Buffer)
		if res.Err != nil {
			return value{result: &inputResult{err: fromRT(res.Err)}}, nil
		}
		return value{result: &inputResult{value: value{text: res.Value}}}, nil
	}
	return value{}, errorAt(x.pos, CodeUnsupportedCode, "unknown built-in operation %q", x.text)
}

// bufferMutation runs one zhexrt Buffer mutation for a buffer.* word: the
// receiver is the call's value, and a cap failure surfaces through rtFail
// as the interpreter's runtime diagnostic with the word as its operation.
func (r *runtime) bufferMutation(x *expression, receiver value, mutate func(*zhexrt.Buffer) *zhexrt.Buffer) (value, error) {
	if _, err := rtFail(func() *zhexrt.Buffer { return mutate(&receiver.buffer.Buffer) }); err != nil {
		return value{}, err
	}
	return receiver, nil
}
