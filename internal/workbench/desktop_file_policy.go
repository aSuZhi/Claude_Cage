package workbench

import (
	"context"
	"errors"
	"os"
	"time"
)

func locateHostFile(path, action string, reveal func(context.Context, string) error) error {
	if action != "open" && action != "reveal" {
		return errors.New("文件操作无效")
	}
	info, err := os.Stat(path)
	if err != nil || (!info.Mode().IsRegular() && !info.IsDir()) {
		return errors.New("文件已移动、删除或无法访问")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return reveal(ctx, path)
}
