package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/go-redis/redis/v8"
)

var ctx = context.Background()
var rdb = redis.NewClient(&redis.Options{
	Addr:     "localhost:6379",
	Password: "", // no password set
	DB:       0,  // use default DB
})
var clients map[int]*redis.Client

// GetProductType return lite or DSED, nvme
func GetProductType() string {
	stype, err := rdb.Get(ctx, "producttype").Result()
	if err != nil && err != redis.Nil {
		log.Printf("read producttype from Redis: %v", err)
	}
	return stype
}

// CreateRedisPool create redis client
func CreateRedisPool(count int) (map[int]*redis.Client, error) {
	clients = make(map[int]*redis.Client)
	clients[0] = rdb
	for i := 1; i <= count; i++ {
		var c = redis.NewClient(&redis.Options{
			Addr:     "localhost:6379",
			Password: "", // no password set
			DB:       i,  // use default DB
		})

		clients[i] = c
		//c.Set(ctx, "status", "disconnected", 0)
	}
	return clients, nil
}

// SetLabelCount set label count
func SetLabelCount(labelcnt int) error {
	return rdb.Set(ctx, "labelcnt", labelcnt, 0).Err()
}

// GetLabelCount get label count
func GetLabelCount() (int, error) {
	return rdb.Get(ctx, "labelcnt").Int()
}

// Publish publis to anywhere
func Publish(label int, key string, value interface{}) (int64, error) {
	client, ok := clients[label]
	if !ok {
		return 0, errors.New("not found label")
	}
	ky := make(map[string]interface{})
	ky["label"] = label
	ky["msg"] = value
	sj, _ := json.Marshal(ky)
	return client.Publish(ctx, key, sj).Result()
}

func ping(label int) error {
	client, ok := clients[label]
	if !ok {
		return errors.New("not found label")
	}
	pong, err := client.Ping(ctx).Result()
	if err != nil {
		return err
	}
	fmt.Println(pong, err)
	return nil
}

// GetTransaction Transaction
func GetTransaction(label int) (map[string]string, error) {
	client, ok := clients[label]
	if !ok {
		return nil, errors.New("not found label")
	}
	result, err := client.HGetAll(ctx, "transaction").Result()
	if err == redis.Nil {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	return result, nil
}

// Set set key value to Redis{key:value}
func Set(label int, key string, value interface{}, expiration time.Duration) error {
	client, ok := clients[label]
	if !ok {
		return errors.New("not found label")
	}
	return client.Set(ctx, key, value, expiration).Err()
}

// GetString get value
func GetString(label int, key string) (string, error) {
	client, ok := clients[label]
	if !ok {
		return "", errors.New("not found label")
	}
	return client.Get(ctx, key).Result()
}

// GetInt get Int
func GetInt(label int, key string) (int, error) {
	client, ok := clients[label]
	if !ok {
		return 0, errors.New("not found label")
	}
	return client.Get(ctx, key).Int()
}

/*
func setProgressbar(label int, values []string) error {
	client, ok := clients[label]
	if !ok {
		return errors.New("not found label")
	}
	if len(values) < 9 {
		return errors.New("parser progress line error")
	}
	kv := make(map[string]interface{})
	kv["speed"] = values[9]
	kv["time"] = values[5]
	kv["est"] = values[8]
	kv["progress"] = values[4]
	kv["optime"] = fmt.Sprintf("%s/%s", kv["time"], kv["est"])

	return client.HSet(ctx, "processing", kv).Err()
}*/

// SetTransaction set key value to trascation,
func SetTransaction(label int, values ...interface{}) error {
	client, ok := clients[label]
	if !ok {
		return errors.New("not found label")
	}
	return client.HSet(ctx, "transaction", values).Err()
}

// GetFloat get float
func GetFloat(label int, key string) (float32, error) {
	client, ok := clients[label]
	if !ok {
		return 0.0, errors.New("not found label")
	}
	return client.Get(ctx, key).Float32()
}

// GetTime get time
func GetTime(label int, key string) (time.Time, error) {
	client, ok := clients[label]
	if !ok {
		return time.Now(), errors.New("not found label")
	}
	return client.Get(ctx, key).Time()
}

// AddSet for sets to redis
func AddSet(label int, key string, values ...interface{}) error {
	client, ok := clients[label]
	if !ok {
		return errors.New("not found label")
	}

	return client.SAdd(ctx, key, values...).Err()

}

// Del remove keys
func Del(label int, key ...string) error {
	client, ok := clients[label]
	if !ok {
		return errors.New("not found label")
	}
	return client.Del(ctx, key...).Err()
}

// ResetDB  init  DB for next Disk
func ResetDB(label int) error {
	client, ok := clients[label]
	if !ok {
		return errors.New("not found label")
	}
	//client.FlushDB(ctx)
	client.Del(ctx, "linuxname", "sglibName", "size", "serialnumber")
	return client.Set(ctx, "status", "disconnected", 0).Err()
}
