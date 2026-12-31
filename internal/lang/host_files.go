package lang

import (
	"os"
	"path/filepath"
	"zhex/internal/zhexrt"
)

func (r *runtime) fileBuiltin(x *expression, args []value) (value, error) {
	switch x.text {
	case "file.read":
		if r.memfs != nil {
			text, err := r.memfs.readFile(x.pos, args[0].text)
			if err != nil {
				return value{result: &inputResult{err: err}}, nil
			}
			return value{result: &inputResult{value: value{text: text}}}, nil
		}
		text, err := readFile(x.pos, args[0].text)
		if err != nil {
			return value{result: &inputResult{err: err}}, nil
		}
		return value{result: &inputResult{value: value{text: text}}}, nil
	case "file.read-bytes":
		if r.memfs != nil {
			return r.memfs.readBytesFile(x.pos, args[0].text, args[1].number), nil
		}
		return readBytesFile(x.pos, args[0].text, args[1].number), nil
	case "file.read-lossy":
		if r.memfs != nil {
			text, err := r.memfs.readLossyFile(x.pos, args[0].text)
			if err != nil {
				return value{result: &inputResult{err: err}}, nil
			}
			return value{result: &inputResult{value: value{text: text}}}, nil
		}
		text, err := readLossyFile(x.pos, args[0].text)
		if err != nil {
			return value{result: &inputResult{err: err}}, nil
		}
		return value{result: &inputResult{value: value{text: text}}}, nil
	case "file.open":
		var f *fileValue
		var err error
		if r.memfs != nil {
			f, err = r.memfs.openFile(x.pos, args[0].text, fileModeLine)
		} else {
			f, err = openFile(x.pos, args[0].text)
		}
		if err != nil {
			return value{result: &inputResult{err: err}}, nil
		}
		return value{result: &inputResult{value: value{file: f}}}, nil
	case "file.open-bytes":
		var f *fileValue
		var err error
		if r.memfs != nil {
			f, err = r.memfs.openFile(x.pos, args[0].text, fileModeBytes)
		} else {
			f, err = openBytesFile(x.pos, args[0].text)
		}
		if err != nil {
			return value{result: &inputResult{err: err}}, nil
		}
		return value{result: &inputResult{value: value{file: f}}}, nil
	case "file.read-line":
		return args[0].file.readLine(x.pos), nil
	case "file.read-chunk":
		return args[0].file.readChunk(x.pos, args[1].number), nil
	case "file.close":
		args[0].file.close()
		return value{}, nil
	case "file.write":
		if r.memfs != nil {
			return r.memfs.writeData(x.pos, args[1].text, []byte(args[0].text), args[2].boolean, 0o644, r.memNow()), nil
		}
		return writeTextFile(x.pos, args[0].text, args[1].text, args[2].boolean), nil
	case "file.write-bytes":
		if r.memfs != nil {
			return r.memfs.writeData(x.pos, args[1].text, args[0].data, args[2].boolean, 0o644, r.memNow()), nil
		}
		return writeBytesFile(x.pos, args[0].data, args[1].text, args[2].boolean), nil
	case "file.list":
		if r.memfs != nil {
			return r.memfs.listDir(x.pos, args[0].text), nil
		}
		folder := args[0].text
		entries, err := osReadDir(folder)
		if err != nil {
			return value{result: &inputResult{err: inspectError(x.pos, CodeFileList, "cannot list %q: %v", folder, err)}}, nil
		}
		if len(entries) > maxCollectionElements {
			return value{result: &inputResult{err: errorAt(x.pos, CodeCollectionLimit, "file.list exceeds element limit")}}, nil
		}
		items := make([]value, len(entries))
		for i, entry := range entries {
			items[i] = value{text: entry.Name()}
		}
		return value{result: &inputResult{value: value{list: &listValue{items: items}}}}, nil
	case "file.exists":
		if r.memfs != nil {
			return r.memfs.exists(args[0].text), nil
		}
		if _, err := osStat(args[0].text); err != nil {
			if os.IsNotExist(err) {
				return value{result: &inputResult{value: value{boolean: false}}}, nil
			}
			return value{result: &inputResult{err: inspectError(x.pos, CodeFileExists, "cannot check %q: %v", args[0].text, err)}}, nil
		}
		return value{result: &inputResult{value: value{boolean: true}}}, nil
	case "file.size":
		if r.memfs != nil {
			return r.memfs.size(x.pos, args[0].text), nil
		}
		path := args[0].text
		info, err := osStat(path)
		if err != nil {
			return value{result: &inputResult{err: inspectError(x.pos, CodeFileSize, "cannot get the size of %q: %v", path, err)}}, nil
		}
		var size int64
		if !info.IsDir() {
			size = int64(info.Size())
		}
		return value{result: &inputResult{value: value{number: zhexrt.I64(size)}}}, nil
	case "file.modified":
		if r.memfs != nil {
			return r.memfs.modified(x.pos, args[0].text), nil
		}
		path := args[0].text
		info, err := osStat(path)
		if err != nil {
			return value{result: &inputResult{err: inspectError(x.pos, CodeFileModified, "cannot get the modification time of %q: %v", path, err)}}, nil
		}
		return value{result: &inputResult{value: value{moment: info.ModTime().UTC()}}}, nil
	case "file.free-space":
		if r.memfs != nil {
			return r.memfs.freeSpace(x.pos, args[0].text), nil
		}
		path := args[0].text
		avail, err := osFreeSpace(path)
		if err != nil {
			return value{result: &inputResult{err: inspectError(x.pos, CodeFileFreeSpace, "cannot get the free space for %q: %v", path, err)}}, nil
		}
		return value{result: &inputResult{value: value{number: zhexrt.I64(avail)}}}, nil
	case "file.join":
		return value{text: joinPath(args[0].text, args[1].text)}, nil
	case "file.base":
		return value{text: filepath.Base(args[0].text)}, nil
	case "file.extension":
		return value{text: filepath.Ext(args[0].text)}, nil
	case "file.directory-of":
		return value{text: filepath.Dir(args[0].text)}, nil
	case "file.make-folder":
		if r.memfs != nil {
			return r.memfs.makeFolder(x.pos, args[0].text, args[1].boolean, 0o755, CodeFileMakeFolder, "cannot create folder %q: %v", r.memNow()), nil
		}
		return createFolder(x.pos, args[0].text, args[1].boolean), nil
	case "file.make-temp-folder":
		if r.memfs != nil {
			return r.memfs.makeTempFolder(x.pos, args[0].text, r.memNow()), nil
		}
		res := zhexrt.FileMakeTempFolder(rtPos(x.pos), args[0].text)
		if res.Err != nil {
			return value{result: &inputResult{err: fromRT(res.Err)}}, nil
		}
		return value{result: &inputResult{value: value{text: res.Value}}}, nil
	case "file.delete":
		if r.memfs != nil {
			return r.memfs.deletePath(x.pos, args[0].text), nil
		}
		return deletePath(x.pos, args[0].text), nil
	case "file.delete-tree":
		if r.memfs != nil {
			return r.memfs.deleteTree(x.pos, args[0].text), nil
		}
		return deleteTree(x.pos, args[0].text), nil
	case "file.move":
		if r.memfs != nil {
			return r.memfs.movePath(x.pos, args[0].text, args[1].text, args[2].boolean), nil
		}
		return movePath(x.pos, args[0].text, args[1].text, args[2].boolean), nil
	case "file.sync":
		if r.memfs != nil {
			return r.memfs.syncPath(x.pos, args[0].text), nil
		}
		return syncPath(x.pos, args[0].text), nil
	case "file.set-mode":
		if r.memfs != nil {
			return r.memfs.setMode(x.pos, args[0].text, args[1].number), nil
		}
		return setMode(x.pos, args[0].text, args[1].number), nil
	case "file.write-private":
		if r.memfs != nil {
			return r.memfs.writeData(x.pos, args[1].text, []byte(args[0].text), false, 0o600, r.memNow()), nil
		}
		return writePrivate(x.pos, args[0].text, args[1].text), nil
	case "file.make-folder-private":
		if r.memfs != nil {
			return r.memfs.makeFolder(x.pos, args[0].text, args[1].boolean, 0o700, CodeFileMode, "cannot create private folder %q: %v", r.memNow()), nil
		}
		return makeFolderPrivate(x.pos, args[0].text, args[1].boolean), nil
	case "file.lock":
		if r.memfs != nil {
			return r.memfs.lockFile(x.pos, args[0].text, args[1].boolean, r.memNow()), nil
		}
		return lockFile(x.pos, args[0].text, args[1].boolean, args[2].boolean, r.cancel), nil
	case "file.unlock":
		if args[0].memLock != nil {
			args[0].memLock.unlock()
			return value{}, nil
		}
		zhexrt.LockUnlock(args[0].lock)
		return value{}, nil
	}
	return value{}, errorAt(x.pos, CodeUnsupportedCode, "unknown built-in operation %q", x.text)
}
