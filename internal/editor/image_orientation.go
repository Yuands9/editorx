package editor

import (
	"bufio"
	"encoding/binary"
	"image"
	"io"
)

func jpegOrientation(source io.Reader) int {
	reader := bufio.NewReader(source)
	if marker, err := reader.Peek(2); err != nil || marker[0] != 0xff || marker[1] != 0xd8 {
		return 1
	}
	_, _ = reader.Discard(2)
	for {
		prefix, err := reader.ReadByte()
		if err != nil || prefix != 0xff {
			return 1
		}
		marker, err := reader.ReadByte()
		for err == nil && marker == 0xff {
			marker, err = reader.ReadByte()
		}
		if err != nil || marker == 0xda || marker == 0xd9 {
			return 1
		}
		var length uint16
		if err := binary.Read(reader, binary.BigEndian, &length); err != nil || length < 2 {
			return 1
		}
		if marker != 0xe1 {
			if _, err := reader.Discard(int(length) - 2); err != nil {
				return 1
			}
			continue
		}
		data := make([]byte, int(length)-2)
		if _, err := io.ReadFull(reader, data); err != nil {
			return 1
		}
		if len(data) >= 6 && string(data[:6]) == "Exif\x00\x00" {
			return exifOrientation(data[6:])
		}
	}
}

func exifOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}
	var order binary.ByteOrder
	switch string(tiff[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return 1
	}
	offset := int64(order.Uint32(tiff[4:8]))
	if order.Uint16(tiff[2:4]) != 42 || offset < 8 || offset > int64(len(tiff)-2) {
		return 1
	}
	entries := tiff[offset:]
	count := int(order.Uint16(entries[:2]))
	entries = entries[2:]
	for index := 0; index < count && len(entries) >= 12; index++ {
		if order.Uint16(entries[:2]) == 0x0112 && order.Uint16(entries[2:4]) == 3 && order.Uint32(entries[4:8]) == 1 {
			orientation := int(order.Uint16(entries[8:10]))
			if orientation >= 1 && orientation <= 8 {
				return orientation
			}
			return 1
		}
		entries = entries[12:]
	}
	return 1
}

func orientAndResizeImage(source image.Image, orientation int, target image.Point) image.Image {
	bounds := source.Bounds()
	size := bounds.Size()
	if orientation >= 5 {
		size.X, size.Y = size.Y, size.X
	}
	output := fitImageSize(size, target)
	if orientation == 1 && size == output {
		return source
	}
	result := image.NewRGBA(image.Rectangle{Max: output})
	width, height := bounds.Dx(), bounds.Dy()
	for y := 0; y < output.Y; y++ {
		row := (2*y + 1) * size.Y / (2 * output.Y)
		for x := 0; x < output.X; x++ {
			column := (2*x + 1) * size.X / (2 * output.X)
			sourceX, sourceY := column, row
			switch orientation {
			case 2:
				sourceX = width - 1 - column
			case 3:
				sourceX, sourceY = width-1-column, height-1-row
			case 4:
				sourceY = height - 1 - row
			case 5:
				sourceX, sourceY = row, column
			case 6:
				sourceX, sourceY = row, height-1-column
			case 7:
				sourceX, sourceY = width-1-row, height-1-column
			case 8:
				sourceX, sourceY = width-1-row, column
			}
			result.Set(x, y, source.At(bounds.Min.X+sourceX, bounds.Min.Y+sourceY))
		}
	}
	return result
}
