package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"os"
)

// addIcon gives a Windows program an icon, as resource 1, by adding a section to the file.
func addIcon(file string, img image.Image) error {
	exe, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	le := binary.LittleEndian
	pe := int(le.Uint32(exe[60:]))
	count, optional := int(le.Uint16(exe[pe+6:])), pe+24
	sections := optional + int(le.Uint16(exe[pe+20:]))
	align, fileAlign := le.Uint32(exe[optional+32:]), le.Uint32(exe[optional+36:])
	headers := int(le.Uint32(exe[optional+60:]))
	added := sections + count*40
	if added+40 > headers || le.Uint16(exe[optional:]) != 0x20b || le.Uint32(exe[optional+112+2*8:]) != 0 {
		return errors.New("this program's layout leaves no room for an icon")
	}
	up := func(v, to uint32) uint32 { return (v + to - 1) / to * to }
	last := exe[added-40:]
	rva := up(le.Uint32(last[12:])+max(le.Uint32(last[8:]), le.Uint32(last[16:])), align)

	rsrc := iconResources(img, rva)
	exe = append(exe, make([]byte, up(uint32(len(exe)), fileAlign)-uint32(len(exe)))...)
	h := append([]byte(".rsrc\x00\x00\x00"), make([]byte, 32)...)
	le.PutUint32(h[8:], uint32(len(rsrc)))
	le.PutUint32(h[12:], rva)
	le.PutUint32(h[16:], up(uint32(len(rsrc)), fileAlign))
	le.PutUint32(h[20:], uint32(len(exe)))
	le.PutUint32(h[36:], 0x40000040) // readable data
	copy(exe[added:], h)
	le.PutUint16(exe[pe+6:], uint16(count+1))
	le.PutUint32(exe[optional+56:], up(rva+uint32(len(rsrc)), align)) // the size once loaded
	le.PutUint32(exe[optional+112+2*8:], rva)
	le.PutUint32(exe[optional+112+2*8+4:], uint32(len(rsrc)))
	exe = append(exe, rsrc...)
	exe = append(exe, make([]byte, up(uint32(len(rsrc)), fileAlign)-uint32(len(rsrc)))...)
	return os.WriteFile(file, exe, 0o755)
}

// iconResources is a resource section to be loaded at rva.
func iconResources(img image.Image, rva uint32) []byte {
	le := binary.LittleEndian
	sizes := []int{16, 24, 32, 48, 64, 128, 256}
	var data [][]byte // each icon, then the group that lists them
	group := []byte{0, 0, 1, 0, byte(len(sizes)), 0}
	for i, s := range sizes {
		p := iconPNG(img, s)
		data = append(data, p)
		group = append(group, byte(s), byte(s), 0, 0, 1, 0, 32, 0)
		group = le.AppendUint32(group, uint32(len(p)))
		group = le.AppendUint16(group, uint16(i+1))
	}
	data = append(data, group)

	// A tree of type, then number, then language, whose tables all come before the data.
	const table, item, leaf, subtable = 16, 8, 16, 1 << 31
	n := len(sizes)
	types := table + 2*item
	groups := types + table + n*item
	languages := groups + table + item
	leaves := languages + (n+1)*(table+item)
	body := leaves + (n+1)*leaf
	var rsrc bytes.Buffer
	put := func(v ...uint32) { _ = binary.Write(&rsrc, le, v) }
	directory := func(items int) { put(0, 0, 0, uint32(items)<<16) }
	directory(2)
	put(3, uint32(types)|subtable, 14, uint32(groups)|subtable)
	directory(n)
	for i := range n {
		put(uint32(i+1), uint32(languages+i*(table+item))|subtable)
	}
	directory(1)
	put(1, uint32(languages+n*(table+item))|subtable)
	for i := range n + 1 {
		directory(1)
		put(1033, uint32(leaves+i*leaf))
	}
	at := body
	for _, d := range data {
		put(rva+uint32(at), uint32(len(d)), 0, 0)
		at += (len(d) + 7) &^ 7
	}
	for _, d := range data {
		rsrc.Write(d)
		rsrc.Write(make([]byte, (len(d)+7)&^7-len(d)))
	}

	return rsrc.Bytes()
}
