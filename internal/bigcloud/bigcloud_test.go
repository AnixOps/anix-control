package bigcloud

import (
	"testing"

	"github.com/AnixOps/anix-control/v5/internal/features"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func openDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&model.Node{}))
	require.NoError(t, db.Create(&model.Node{ID: 1, Name: "plain", Host: "a.example.com"}).Error)
	require.NoError(t, db.Create(&model.Node{ID: 2, Name: "cloud", Host: "b.example.com", HostingType: model.HostingBigCloud}).Error)
	return db
}

func devBuild(t *testing.T) {
	t.Helper()
	features.SetVersion("5.0.0-rc.1.dev.1")
	t.Cleanup(func() { features.SetVersion("5.0.0") })
}

func TestNormalize(t *testing.T) {
	devBuild(t)
	for input, want := range map[string]string{"": "standard", " standard ": "standard", "big_cloud": "big_cloud"} {
		got, err := Normalize(input)
		require.NoError(t, err, input)
		require.Equal(t, want, got)
	}
	_, err := Normalize("cloud")
	require.ErrorIs(t, err, ErrInvalidHostingType)

	features.SetVersion("5.0.0")
	_, err = Normalize("big_cloud")
	require.ErrorIs(t, err, ErrFeatureDisabled)
	got, err := Normalize("")
	require.NoError(t, err)
	require.Equal(t, "standard", got)
}

func TestNodeDefaultsToStandard(t *testing.T) {
	db := openDB(t)
	var node model.Node
	require.NoError(t, db.First(&node, 1).Error)
	require.Equal(t, model.HostingStandard, node.HostingType)
}

func TestRefsAndRefuse(t *testing.T) {
	db := openDB(t)
	devBuild(t)
	refs, err := Refs(db)
	require.NoError(t, err)
	require.Equal(t, map[string]bool{"proxy-2": true}, refs)

	require.NoError(t, Refuse(db, "proxy-1", "join the mesh"))
	require.NoError(t, Refuse(db, "forward-2", "join the mesh"), "a forward node is never a big-cloud node")
	require.NoError(t, Refuse(db, "nonsense", "join the mesh"))
	err = Refuse(db, "proxy-2", "join the mesh")
	require.ErrorIs(t, err, ErrBigCloudNode)
	require.Contains(t, err.Error(), "proxy-2")

	features.SetVersion("5.0.0")
	refs, err = Refs(db)
	require.NoError(t, err)
	require.Empty(t, refs, "the feature is off")
	require.NoError(t, Refuse(db, "proxy-2", "join the mesh"))
}

func TestWithoutTheColumn(t *testing.T) {
	devBuild(t)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	require.NoError(t, db.Exec("CREATE TABLE v5_node (id integer PRIMARY KEY, name text)").Error)
	refs, err := Refs(db)
	require.NoError(t, err)
	require.Empty(t, refs)
}
