package ext

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"azml-go/config"
	"azml-go/types"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

type DatabaseManager struct {
	client            *mongo.Client
	usersCol          *mongo.Collection
	settingsCol       *mongo.Collection
	peersCol          *mongo.Collection
	tasksCol          *mongo.Collection
	isMongo           bool
	localFile         string
	localSettingsFile string
	fileLock          sync.Mutex
}

var (
	DB   *DatabaseManager
	once sync.Once
)

func GetDB() *DatabaseManager {
	return DB
}

func InitDB() *DatabaseManager {
	once.Do(func() {
		cfg := config.Get()
		mgr := &DatabaseManager{
			localFile:         "user_data.json",
			localSettingsFile: "bot_settings.json",
		}

		if cfg.DatabaseURL != "" {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()

			clientOpts := options.Client().ApplyURI(cfg.DatabaseURL)
			client, err := mongo.Connect(ctx, clientOpts)
			if err == nil && client.Ping(ctx, nil) == nil {
				mgr.client = client
				name := databaseName(ctx, client, cfg.BotToken)
				mgr.usersCol = client.Database(name).Collection("users")
				mgr.settingsCol = client.Database(name).Collection("settings")
				mgr.peersCol = client.Database(name).Collection("peers")
				mgr.tasksCol = client.Database(name).Collection("tasks")
				mgr.isMongo = true
				log.Printf("[DB] Connected to MongoDB successfully (database %s)", name)
			} else {
				log.Printf("[DB] MongoDB connection failed (%v), falling back to local file", err)
			}
		}

		if !mgr.isMongo {
			log.Println("[DB] Using local JSON storage for user & bot persistence")
		}

		DB = mgr
	})
	return DB
}

func (d *DatabaseManager) LoadAllUsers(userMap *types.SafeUserMap) error {
	if d.isMongo {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		cursor, err := d.usersCol.Find(ctx, bson.M{})
		if err != nil {
			return err
		}
		defer cursor.Close(ctx)

		for cursor.Next(ctx) {
			var u types.UserSettings
			if err := cursor.Decode(&u); err == nil {
				userMap.Set(&u)
			}
		}
		return cursor.Err()
	}

	d.fileLock.Lock()
	defer d.fileLock.Unlock()

	data, err := os.ReadFile(d.localFile)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}

	var users map[int64]*types.UserSettings
	if err := json.Unmarshal(data, &users); err != nil {
		return err
	}

	for _, u := range users {
		userMap.Set(u)
	}
	return nil
}

func (d *DatabaseManager) SaveUser(u *types.UserSettings) error {
	if d.isMongo {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		opts := options.Replace().SetUpsert(true)
		_, err := d.usersCol.ReplaceOne(ctx, bson.M{"_id": u.UserID}, u, opts)
		return err
	}

	d.fileLock.Lock()
	defer d.fileLock.Unlock()

	var users map[int64]*types.UserSettings
	data, err := os.ReadFile(d.localFile)
	if err == nil {
		_ = json.Unmarshal(data, &users)
	}
	if users == nil {
		users = make(map[int64]*types.UserSettings)
	}

	users[u.UserID] = u
	newData, err := json.MarshalIndent(users, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(d.localFile, newData, 0644)
}

func (d *DatabaseManager) LoadAllBotSettings() (map[string]string, error) {
	if d == nil {
		return nil, nil
	}
	if d.isMongo {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		cursor, err := d.settingsCol.Find(ctx, bson.M{})
		if err != nil {
			return nil, err
		}
		defer cursor.Close(ctx)

		settings := make(map[string]string)
		for cursor.Next(ctx) {
			var doc struct {
				Key   string `bson:"_id"`
				Value string `bson:"value"`
			}
			if err := cursor.Decode(&doc); err == nil && doc.Key != "" {
				settings[doc.Key] = doc.Value
			}
		}
		return settings, cursor.Err()
	}

	d.fileLock.Lock()
	defer d.fileLock.Unlock()

	data, err := os.ReadFile(d.localSettingsFile)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	var settings map[string]string
	if err := json.Unmarshal(data, &settings); err != nil {
		return nil, err
	}
	return settings, nil
}

// DeleteBotSetting removes a saved /bs value (the deploy value is used again).
func (d *DatabaseManager) DeleteBotSetting(key string) error {
	if d == nil {
		return nil
	}
	if d.isMongo {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, err := d.settingsCol.DeleteOne(ctx, bson.M{"_id": key})
		return err
	}
	return d.SaveBotSetting(key, "") // the file store drops empty values
}

func (d *DatabaseManager) SaveBotSetting(key, val string) error {
	if d == nil {
		return nil
	}
	if d.isMongo {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		opts := options.Update().SetUpsert(true)
		_, err := d.settingsCol.UpdateOne(
			ctx,
			bson.M{"_id": key},
			bson.M{"$set": bson.M{"value": val, "updated_at": time.Now()}},
			opts,
		)
		return err
	}

	d.fileLock.Lock()
	defer d.fileLock.Unlock()

	settings := make(map[string]string)
	data, err := os.ReadFile(d.localSettingsFile)
	if err == nil {
		_ = json.Unmarshal(data, &settings)
	}

	if val == "" {
		delete(settings, key)
	} else {
		settings[key] = val
	}

	newData, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(d.localSettingsFile, newData, 0644)
}

func (d *DatabaseManager) GetBotSetting(key string) (string, error) {
	if d == nil {
		return "", nil
	}
	if d.isMongo {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		var doc struct {
			Key   string `bson:"_id"`
			Value string `bson:"value"`
		}
		err := d.settingsCol.FindOne(ctx, bson.M{"_id": key}).Decode(&doc)
		if err != nil {
			return "", err
		}
		return doc.Value, nil
	}

	settings, err := d.LoadAllBotSettings()
	if err != nil {
		return "", err
	}
	return settings[key], nil
}

// ---- peers: Telegram access hashes, kept so channels/users resolve right after a restart ----

const localPeersFile = "peers.json"

// LoadPeers returns every saved access hash ("c:<id>" bot channels, "u:<id>" users,
// "uc:<id>" channels seen by the user session).
func (d *DatabaseManager) LoadPeers() map[string]int64 {
	out := map[string]int64{}
	if d == nil {
		return out
	}
	if d.isMongo && d.peersCol != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		cur, err := d.peersCol.Find(ctx, bson.M{})
		if err != nil {
			log.Printf("[DB] Loading peers failed: %v", err)
			return out
		}
		defer cur.Close(ctx)
		for cur.Next(ctx) {
			var doc struct {
				Key  string `bson:"_id"`
				Hash int64  `bson:"hash"`
			}
			if cur.Decode(&doc) == nil && doc.Key != "" && doc.Hash != 0 {
				out[doc.Key] = doc.Hash
			}
		}
		return out
	}
	d.fileLock.Lock()
	defer d.fileLock.Unlock()
	if data, err := os.ReadFile(localPeersFile); err == nil {
		_ = json.Unmarshal(data, &out)
	}
	return out
}

// SavePeer stores one access hash (0 removes it).
func (d *DatabaseManager) SavePeer(key string, hash int64) {
	if d == nil || key == "" {
		return
	}
	if d.isMongo && d.peersCol != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var err error
		if hash == 0 {
			_, err = d.peersCol.DeleteOne(ctx, bson.M{"_id": key})
		} else {
			_, err = d.peersCol.UpdateOne(ctx, bson.M{"_id": key},
				bson.M{"$set": bson.M{"hash": hash, "updated_at": time.Now()}},
				options.Update().SetUpsert(true))
		}
		if err != nil {
			log.Printf("[DB] Saving peer %s failed: %v", key, err)
		}
		return
	}
	d.fileLock.Lock()
	defer d.fileLock.Unlock()
	peers := map[string]int64{}
	if data, err := os.ReadFile(localPeersFile); err == nil {
		_ = json.Unmarshal(data, &peers)
	}
	if hash == 0 {
		delete(peers, key)
	} else {
		peers[key] = hash
	}
	if data, err := json.Marshal(peers); err == nil {
		_ = os.WriteFile(localPeersFile, data, 0644)
	}
}

// databaseName gives every bot its own database on the same DATABASE_URL, so several bots
// can share one MongoDB without mixing settings. The first bot keeps "azml" (old data stays);
// another bot gets "azml_<bot id>". DATABASE_NAME overrides it.
func databaseName(ctx context.Context, client *mongo.Client, botToken string) string {
	if n := strings.TrimSpace(os.Getenv("DATABASE_NAME")); n != "" {
		return n
	}
	botID := strings.SplitN(strings.TrimSpace(botToken), ":", 2)[0]
	if botID == "" {
		return "azml"
	}
	col := client.Database("azml").Collection("settings")
	var doc struct {
		Value string `bson:"value"`
	}
	err := col.FindOne(ctx, bson.M{"_id": "_OWNER_BOT_ID"}).Decode(&doc)
	switch {
	case err == nil && doc.Value == botID:
		return "azml"
	case err == nil && doc.Value != "":
		return "azml_" + botID
	}
	// "azml" has no owner yet: the bot that used it so far (or the first one) takes it
	_, _ = col.UpdateOne(ctx, bson.M{"_id": "_OWNER_BOT_ID"},
		bson.M{"$set": bson.M{"value": botID}}, options.Update().SetUpsert(true))
	return "azml"
}

// ---- running tasks (INCOMPLETE_TASK_NOTIFIER): saved at start, removed at the end ----

type RunningTask struct {
	ID        string `bson:"_id"`
	ChatID    int64  `bson:"chat_id"`
	MessageID int    `bson:"message_id"`
	UserID    int64  `bson:"user_id"`
	User      string `bson:"user"`
	Name      string `bson:"name"`
}

func (d *DatabaseManager) SaveRunningTask(t RunningTask) {
	if d == nil || !d.isMongo || d.tasksCol == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = d.tasksCol.UpdateOne(ctx, bson.M{"_id": t.ID}, bson.M{"$set": t}, options.Update().SetUpsert(true))
}

func (d *DatabaseManager) RemoveRunningTask(id string) {
	if d == nil || !d.isMongo || d.tasksCol == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = d.tasksCol.DeleteOne(ctx, bson.M{"_id": id})
}

// TakeRunningTasks returns the tasks left from before the restart and clears them.
func (d *DatabaseManager) TakeRunningTasks() []RunningTask {
	if d == nil || !d.isMongo || d.tasksCol == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cur, err := d.tasksCol.Find(ctx, bson.M{})
	if err != nil {
		return nil
	}
	defer cur.Close(ctx)
	var out []RunningTask
	for cur.Next(ctx) {
		var t RunningTask
		if cur.Decode(&t) == nil {
			out = append(out, t)
		}
	}
	_, _ = d.tasksCol.DeleteMany(ctx, bson.M{})
	return out
}

// DBSummary: a read-only report of what the MongoDB holds: every database with its size and its
// collections (documents, data size, size on disk), biggest first. It only reads; nothing is changed.
func (d *DatabaseManager) DBSummary(ctx context.Context) (string, error) {
	if d == nil || !d.isMongo || d.client == nil {
		return "", fmt.Errorf("MongoDB is not connected (the bot uses local files)")
	}
	cur := d.usersCol.Database().Name()
	type colInfo struct {
		name              string
		count, size, disk int64
	}
	fmtSize := func(n int64) string { return GetReadableFileSize(n) }
	var sb strings.Builder
	dbs, err := d.client.ListDatabases(ctx, bson.M{})
	names := []string{cur}
	sizes := map[string]int64{}
	if err == nil {
		names = names[:0]
		sort.Slice(dbs.Databases, func(i, j int) bool { return dbs.Databases[i].SizeOnDisk > dbs.Databases[j].SizeOnDisk })
		for _, db := range dbs.Databases {
			names = append(names, db.Name)
			sizes[db.Name] = db.SizeOnDisk
		}
		sb.WriteString(fmt.Sprintf("Total on disk: %s in %d databases\n\n", fmtSize(dbs.TotalSize), len(dbs.Databases)))
	} else {
		sb.WriteString(fmt.Sprintf("(listDatabases is not allowed for this user: %v; showing the bot's database only)\n\n", err))
	}
	for _, name := range names {
		if name == "local" || name == "config" {
			continue
		}
		mark := ""
		if name == cur {
			mark = "  <- this bot"
		}
		sb.WriteString(fmt.Sprintf("DB %s  (%s)%s\n", name, fmtSize(sizes[name]), mark))
		colNames, err := d.client.Database(name).ListCollectionNames(ctx, bson.M{})
		if err != nil {
			sb.WriteString(fmt.Sprintf("  cannot list collections: %v\n\n", err))
			continue
		}
		var cols []colInfo
		for _, cn := range colNames {
			var st struct {
				Count       int64 `bson:"count"`
				Size        int64 `bson:"size"`
				StorageSize int64 `bson:"storageSize"`
			}
			if err := d.client.Database(name).RunCommand(ctx, bson.D{{Key: "collStats", Value: cn}}).Decode(&st); err != nil {
				cols = append(cols, colInfo{name: cn})
				continue
			}
			cols = append(cols, colInfo{cn, st.Count, st.Size, st.StorageSize})
		}
		sort.Slice(cols, func(i, j int) bool { return cols[i].disk > cols[j].disk })
		for _, c := range cols {
			sb.WriteString(fmt.Sprintf("  %-28s %9d docs  data %-9s disk %s\n", c.name, c.count, fmtSize(c.size), fmtSize(c.disk)))
		}
		sb.WriteString("\n")
	}
	return sb.String(), nil
}

// ---- DB manager (mini app of /dbinfo, owner only) ----

// DBColInfo / DBInfoItem: one collection / one database as the DB manager shows them.
type DBColInfo struct {
	Name string `json:"name"`
	Docs int64  `json:"docs"`
	Data int64  `json:"data"`
	Disk int64  `json:"disk"`
}

type DBInfoItem struct {
	Name      string      `json:"name"`
	Size      int64       `json:"size"`
	Current   bool        `json:"current"`
	Protected bool        `json:"protected"`
	Cols      []DBColInfo `json:"cols"`
}

// DBProtected: the database of this bot and the system ones can never be dropped here.
func (d *DatabaseManager) DBProtected(name string) bool {
	switch name {
	case "admin", "local", "config":
		return true
	}
	return d != nil && d.usersCol != nil && name == d.usersCol.Database().Name()
}

// DBOverview: every database with its collections (biggest first) and the total size on disk.
func (d *DatabaseManager) DBOverview(ctx context.Context) ([]DBInfoItem, int64, error) {
	if d == nil || !d.isMongo || d.client == nil {
		return nil, 0, fmt.Errorf("MongoDB is not connected")
	}
	cur := d.usersCol.Database().Name()
	dbs, err := d.client.ListDatabases(ctx, bson.M{})
	var names []string
	sizes := map[string]int64{}
	var total int64
	if err == nil {
		sort.Slice(dbs.Databases, func(i, j int) bool { return dbs.Databases[i].SizeOnDisk > dbs.Databases[j].SizeOnDisk })
		for _, db := range dbs.Databases {
			names = append(names, db.Name)
			sizes[db.Name] = db.SizeOnDisk
		}
		total = dbs.TotalSize
	} else {
		names = []string{cur}
	}
	var out []DBInfoItem
	for _, name := range names {
		if name == "local" || name == "config" {
			continue
		}
		item := DBInfoItem{Name: name, Size: sizes[name], Current: name == cur, Protected: d.DBProtected(name)}
		colNames, err := d.client.Database(name).ListCollectionNames(ctx, bson.M{})
		if err == nil {
			for _, cn := range colNames {
				var st struct {
					Count       int64 `bson:"count"`
					Size        int64 `bson:"size"`
					StorageSize int64 `bson:"storageSize"`
				}
				c := DBColInfo{Name: cn}
				if e := d.client.Database(name).RunCommand(ctx, bson.D{{Key: "collStats", Value: cn}}).Decode(&st); e == nil {
					c.Docs, c.Data, c.Disk = st.Count, st.Size, st.StorageSize
				}
				item.Cols = append(item.Cols, c)
			}
			sort.Slice(item.Cols, func(i, j int) bool { return item.Cols[i].Disk > item.Cols[j].Disk })
		}
		out = append(out, item)
	}
	return out, total, nil
}

// DBDrop removes a collection (col != "") or a whole database. Protected databases are refused.
func (d *DatabaseManager) DBDrop(ctx context.Context, db, col string) error {
	if d == nil || !d.isMongo || d.client == nil {
		return fmt.Errorf("MongoDB is not connected")
	}
	if db == "" || d.DBProtected(db) {
		return fmt.Errorf("this database is protected")
	}
	if col == "" {
		return d.client.Database(db).Drop(ctx)
	}
	return d.client.Database(db).Collection(col).Drop(ctx)
}

// DBExport: a collection as extended JSON lines (one document per line), at most maxBytes.
func (d *DatabaseManager) DBExport(ctx context.Context, db, col string, maxBytes int) ([]byte, error) {
	if d == nil || !d.isMongo || d.client == nil {
		return nil, fmt.Errorf("MongoDB is not connected")
	}
	cur, err := d.client.Database(db).Collection(col).Find(ctx, bson.M{})
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	var buf []byte
	for cur.Next(ctx) {
		line, err := bson.MarshalExtJSON(cur.Current, true, false)
		if err != nil {
			continue
		}
		buf = append(buf, line...)
		buf = append(buf, '\n')
		if len(buf) > maxBytes {
			return nil, fmt.Errorf("the collection is bigger than %s: too big to export", GetReadableFileSize(int64(maxBytes)))
		}
	}
	return buf, cur.Err()
}
