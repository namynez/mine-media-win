package main

import (
	"archive/zip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// zip 안에서 이름이 name 으로 끝나는 파일 하나를 dest 로
func unzipOne(zp, name, dest string) error {
	r, err := zip.OpenReader(zp)
	if err != nil {
		return err
	}
	defer r.Close()
	for _, f := range r.File {
		if strings.EqualFold(filepath.Base(f.Name), name) {
			rc, err := f.Open()
			if err != nil {
				return err
			}
			defer rc.Close()
			out, err := os.Create(dest + ".part")
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, rc); err != nil {
				out.Close()
				return err
			}
			out.Close()
			return os.Rename(dest+".part", dest)
		}
	}
	return errors.New(name + " 을(를) 압축 파일에서 찾지 못했습니다")
}
