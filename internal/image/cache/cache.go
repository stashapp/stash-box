package cache

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/gofrs/uuid"
	"github.com/stashapp/stash-box/internal/config"
	"github.com/stashapp/stash-box/pkg/logger"
)

// CacheManager handles caching of resized images
type cacheManager struct {
	path string
}

var (
	instance *cacheManager
	once     sync.Once
)

func GetCacheManager() *cacheManager {
	once.Do(func() {
		resizeConfig := config.GetImageResizeConfig()
		if resizeConfig == nil || !resizeConfig.Enabled || len(resizeConfig.CachePath) == 0 {
			logger.Debugf("image cache not enabled")
			return
		}

		if err := os.MkdirAll(resizeConfig.CachePath, 0755); err != nil {
			logger.Errorf("Failed to initialize cache directory: %v", err)
			return
		}

		logger.Debugf("image cache enabled in: %s", resizeConfig.CachePath)

		instance = &cacheManager{}
		instance.path = resizeConfig.CachePath
	})
	return instance
}

func (c *cacheManager) getItemPath(id uuid.UUID, size int) string {
	filename := fmt.Sprintf("%s_%d", id.String(), size)
	return filepath.Join(c.path, filename)
}

func (c *cacheManager) Read(id uuid.UUID, size int) (io.ReadCloser, error) {
	filePath := c.getItemPath(id, size)
	return os.Open(filePath)
}

func (c *cacheManager) Write(id uuid.UUID, size int, data []byte) error {
	filePath := c.getItemPath(id, size)
	return os.WriteFile(filePath, data, 0644)
}

// The route accepts only these explicit sizes. A configured default can
// also generate a cached variant when the request omits the size.
var allowedSizes = []int{300, 600, 1280}

func IsAllowedSize(size int) bool {
	return slices.Contains(allowedSizes, size)
}

func (c *cacheManager) Delete(id uuid.UUID) error {
	// Look up exact paths instead of scanning the whole directory per image.
	sizes := allowedSizes
	if size := config.GetImageMaxSize(); size != nil && !IsAllowedSize(*size) {
		sizes = append(sizes, *size)
	}
	for _, size := range sizes {
		if err := os.Remove(c.getItemPath(id, size)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}
