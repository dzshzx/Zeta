package main

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// zeta-helper 也是 Release 的资产：主机装它时自己从 Release 下载，下不动才由客户端传（见 client/hostlink 的 Program.Ensure）。
// 资产取自签好的 APK 里带的那两份（assets/zeta-helper/linux-<架构>），gzip 压过。客户端按自己带的那一份的哈希核对下载到的内容，
// 所以资产解开后要和包里的逐字节相同。资产的名字同 hub/host 的 programDownload。

// helperArches 是 zeta-helper 的两个架构（GOARCH 的写法）。
var helperArches = []string{"amd64", "arm64"}

func helperAsset(arch string) string { return "zeta-helper-linux-" + arch + ".gz" }

// apkHelper 读出 apk 里带的 zeta-helper（架构 arch 的那一份）。
func apkHelper(apk, arch string) ([]byte, error) {
	z, err := zip.OpenReader(apk)
	if err != nil {
		return nil, fmt.Errorf("%s 打不开：%w", filepath.Base(apk), err)
	}
	defer z.Close()
	name := "assets/zeta-helper/linux-" + arch
	f, err := z.Open(name)
	if err != nil {
		return nil, fmt.Errorf("%s 里没有 %s：%w", filepath.Base(apk), name, err)
	}
	defer f.Close()
	return io.ReadAll(f)
}

// writeHelpers 把 apk 里带的两份 zeta-helper 各压成一个资产写进 dir。
func writeHelpers(dir, apk string) error {
	for _, arch := range helperArches {
		data, err := apkHelper(apk, arch)
		if err != nil {
			return err
		}
		var packed bytes.Buffer
		w := gzip.NewWriter(&packed)
		if _, err := w.Write(data); err != nil {
			return err
		}
		if err := w.Close(); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, helperAsset(arch)), packed.Bytes(), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// checkHelpers 核对 dir 里的两个 zeta-helper 资产解开后和 apk 里带的逐字节相同。
func checkHelpers(dir, apk string) error {
	for _, arch := range helperArches {
		want, err := apkHelper(apk, arch)
		if err != nil {
			return err
		}
		packed, err := os.ReadFile(filepath.Join(dir, helperAsset(arch)))
		if err != nil {
			return err
		}
		r, err := gzip.NewReader(bytes.NewReader(packed))
		if err != nil {
			return fmt.Errorf("%s 不是 gzip：%w", helperAsset(arch), err)
		}
		got, err := io.ReadAll(r)
		if err != nil {
			return fmt.Errorf("%s 解不开：%w", helperAsset(arch), err)
		}
		if !bytes.Equal(got, want) {
			return fmt.Errorf("%s 解开后和 %s 里带的 zeta-helper 不一样", helperAsset(arch), filepath.Base(apk))
		}
	}
	return nil
}
