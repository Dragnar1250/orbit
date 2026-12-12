// winres rebuilds rsrc_windows_amd64.syso: the app icon from an .ico file, and the version
// block taken from the current .syso with its numbers set to the new version.
//
//	go run ./tools/winres -ico assets/orbit.ico -ver 1.23.0 -syso rsrc_windows_amd64.syso
package main

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"flag"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"unicode/utf16"
)

var le = binary.LittleEndian

// findRes returns the data of resource type/id from a .rsrc section (section-relative offsets).
// windres writes the tree to .rsrc$01 and the data to .rsrc$02 (data offsets then count from $02).
func findRes(sec, data []byte, typ uint32) []byte {
	var walk func(off uint32, depth int, want uint32) []byte
	walk = func(off uint32, depth int, want uint32) []byte {
		n := uint32(le.Uint16(sec[off+12:])) + uint32(le.Uint16(sec[off+14:]))
		for i := uint32(0); i < n; i++ {
			e := off + 16 + i*8
			id, to := le.Uint32(sec[e:]), le.Uint32(sec[e+4:])
			if depth == 0 && id != want {
				continue
			}
			if to&0x80000000 != 0 {
				if r := walk(to&0x7FFFFFFF, depth+1, want); r != nil {
					return r
				}
				continue
			}
			at, size := le.Uint32(sec[to:]), le.Uint32(sec[to+4:])
			return data[at : at+size]
		}
		return nil
	}
	return walk(0, 0, typ)
}

func u16le(s string) []byte {
	var b bytes.Buffer
	for _, r := range utf16.Encode([]rune(s)) {
		binary.Write(&b, le, r)
	}
	return b.Bytes()
}

type res struct {
	typ, id uint32
	data    []byte
}

func main() {
	icoPath := flag.String("ico", "assets/orbit.ico", "icon")
	ver := flag.String("ver", "", "version, e.g. 1.23.0")
	sysoPath := flag.String("syso", "rsrc_windows_amd64.syso", ".syso to read the version block from and write")
	flag.Parse()

	f, err := pe.Open(*sysoPath)
	if err != nil {
		log.Fatal(err)
	}
	var sec, data []byte
	if s := f.Section(".rsrc"); s != nil {
		sec, _ = s.Data()
		data = sec
	} else if s1, s2 := f.Section(".rsrc$01"), f.Section(".rsrc$02"); s1 != nil && s2 != nil {
		sec, _ = s1.Data()
		data, _ = s2.Data()
	}
	f.Close()
	if sec == nil {
		log.Fatal("no .rsrc in ", *sysoPath)
	}
	vb := findRes(sec, data, 16)
	if k := bytes.Index(data, u16le("VS_VERSION_INFO")); k >= 6 { // windres: offsets live in symbols; find the block itself
		vb = data[k-6 : k-6+int(le.Uint16(data[k-6:]))]
	}
	if vb == nil {
		log.Fatal("no version block in ", *sysoPath)
	}
	vb = append([]byte(nil), vb...)
	if *ver != "" { // numbers in VS_FIXEDFILEINFO and the "FileVersion"/"ProductVersion" strings
		p := strings.Split(*ver, ".")
		var n [4]uint32
		for i := 0; i < len(p) && i < 4; i++ {
			v, _ := strconv.Atoi(p[i])
			n[i] = uint32(v)
		}
		i := bytes.Index(vb, []byte{0xBD, 0x04, 0xEF, 0xFE})
		if i < 0 {
			log.Fatal("no VS_FIXEDFILEINFO")
		}
		for _, o := range []int{8, 16} { // file version, product version
			le.PutUint32(vb[i+o:], n[0]<<16|n[1])
			le.PutUint32(vb[i+o+4:], n[2]<<16|n[3])
		}
		for _, key := range []string{"FileVersion", "ProductVersion"} {
			k := bytes.Index(vb, u16le(key))
			if k < 0 {
				continue
			}
			vs := k + len(u16le(key)) + 2 // the key's terminating zero
			for vs%4 != 0 {
				vs++
			}
			end := vs
			for le.Uint16(vb[end:]) != 0 {
				end += 2
			}
			old := (end - vs) / 2
			nv := *ver
			if len(nv) > old {
				log.Fatalf("%s %q longer than the old one (%d chars)", key, nv, old)
			}
			nv += strings.Repeat("\x00", old-len(nv))
			copy(vb[vs:end], u16le(nv))
		}
	}

	ico, err := os.ReadFile(*icoPath)
	if err != nil {
		log.Fatal(err)
	}
	count := int(le.Uint16(ico[4:]))
	var rs []res
	var grp bytes.Buffer
	binary.Write(&grp, le, []uint16{0, 1, uint16(count)})
	for i := 0; i < count; i++ {
		e := ico[6+16*i:]
		size, off := le.Uint32(e[8:]), le.Uint32(e[12:])
		rs = append(rs, res{3, uint32(i + 1), ico[off : off+size]})
		grp.Write(e[:12])
		binary.Write(&grp, le, uint16(i+1))
	}
	rs = append(rs, res{14, 1, grp.Bytes()}, res{16, 1, vb})
	out := build(rs)
	if err := os.WriteFile(*sysoPath, out, 0o644); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%s: %d icons, version %q, %d bytes\n", *sysoPath, count, *ver, len(out))
}

// build writes a COFF object with one .rsrc section holding rs (types and ids ascending).
func build(rs []res) []byte {
	var types []uint32
	byType := map[uint32][]res{}
	for _, r := range rs {
		if byType[r.typ] == nil {
			types = append(types, r.typ)
		}
		byType[r.typ] = append(byType[r.typ], r)
	}
	// layout: root dir, type dirs, lang dirs, data entries, data
	dirSize := func(n int) uint32 { return 16 + 8*uint32(n) }
	off := dirSize(len(types))
	typeOff := map[uint32]uint32{}
	for _, t := range types {
		typeOff[t] = off
		off += dirSize(len(byType[t]))
	}
	langOff := make([]uint32, len(rs))
	idx := 0
	order := []res{}
	for _, t := range types {
		for _, r := range byType[t] {
			langOff[idx] = off
			off += dirSize(1)
			order = append(order, r)
			idx++
		}
	}
	entOff := make([]uint32, len(order))
	for i := range order {
		entOff[i] = off
		off += 16
	}
	dataOff := make([]uint32, len(order))
	for i, r := range order {
		off = (off + 7) &^ 7
		dataOff[i] = off
		off += uint32(len(r.data))
	}
	sec := make([]byte, (off+7)&^7)
	dir := func(at uint32, entries [][2]uint32) {
		le.PutUint16(sec[at+14:], uint16(len(entries)))
		for i, e := range entries {
			le.PutUint32(sec[at+16+uint32(i)*8:], e[0])
			le.PutUint32(sec[at+20+uint32(i)*8:], e[1])
		}
	}
	var root [][2]uint32
	for _, t := range types {
		root = append(root, [2]uint32{t, typeOff[t] | 0x80000000})
	}
	dir(0, root)
	idx = 0
	var relocs []uint32
	for _, t := range types {
		var ids [][2]uint32
		for _, r := range byType[t] {
			ids = append(ids, [2]uint32{r.id, langOff[idx] | 0x80000000})
			dir(langOff[idx], [][2]uint32{{0x409, entOff[idx]}})
			le.PutUint32(sec[entOff[idx]:], dataOff[idx]) // made an RVA by the linker (reloc below)
			le.PutUint32(sec[entOff[idx]+4:], uint32(len(r.data)))
			copy(sec[dataOff[idx]:], r.data)
			relocs = append(relocs, entOff[idx])
			idx++
		}
		dir(typeOff[t], ids)
	}
	var b bytes.Buffer
	const hdr = 20 + 40
	relocAt := uint32(hdr + len(sec))
	symAt := relocAt + uint32(10*len(relocs))
	binary.Write(&b, le, struct {
		Machine, NSect          uint16
		Time, SymPtr, NSym      uint32
		OptSize, Characteristic uint16
	}{0x8664, 1, 0, symAt, 1, 0, 0})
	name := [8]byte{'.', 'r', 's', 'r', 'c'}
	b.Write(name[:])
	binary.Write(&b, le, []uint32{0, 0, uint32(len(sec)), hdr, relocAt, 0})
	binary.Write(&b, le, []uint16{uint16(len(relocs)), 0})
	binary.Write(&b, le, uint32(0x40000040))
	b.Write(sec)
	for _, r := range relocs {
		binary.Write(&b, le, r)
		binary.Write(&b, le, uint32(0))
		binary.Write(&b, le, uint16(3)) // IMAGE_REL_AMD64_ADDR32NB
	}
	b.Write(name[:])
	binary.Write(&b, le, uint32(0))
	binary.Write(&b, le, int16(1))
	binary.Write(&b, le, uint16(0))
	b.Write([]byte{3, 0}) // static, no aux
	binary.Write(&b, le, uint32(4))
	return b.Bytes()
}
