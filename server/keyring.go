package main

import (
	"errors"
	"time"

	"github.com/godbus/dbus/v5"
)

// The master key that encrypts the device keys lives in the desktop's keyring (GNOME Keyring, KWallet, KeePassXC),
// reached through the freedesktop Secret Service interface.

const (
	secretsName   = "org.freedesktop.secrets"
	secretsPath   = dbus.ObjectPath("/org/freedesktop/secrets")
	secretsIface  = "org.freedesktop.Secret."
	keyringWait   = 90 * time.Second // time to type the keyring password
	keyringLimit  = 2 * time.Minute
	keyringAppKey = "trucksim-gps-linux"
)

type secretValue struct {
	Session     dbus.ObjectPath
	Parameters  []byte
	Value       []byte
	ContentType string
}

type keyring struct {
	conn    *dbus.Conn
	session dbus.ObjectPath
}

func (k *keyring) service() dbus.BusObject { return k.conn.Object(secretsName, secretsPath) }

// masterKey returns the key for this settings file, creating it on first use. A keyring that never answers must not keep
// the program from starting.
func masterKey(pcID string) ([]byte, error) {
	type answer struct {
		key []byte
		err error
	}
	answers := make(chan answer, 1)
	go func() {
		key, err := readMasterKey(pcID)
		answers <- answer{key, err}
	}()
	select {
	case a := <-answers:
		return a.key, a.err
	case <-time.After(keyringLimit):
		return nil, errors.New("the keyring does not answer")
	}
}

func readMasterKey(pcID string) ([]byte, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	k := &keyring{conn: conn}
	var ignored dbus.Variant
	if err := k.service().Call(secretsIface+"Service.OpenSession", 0, "plain", dbus.MakeVariant("")).Store(&ignored, &k.session); err != nil {
		return nil, err
	}
	attributes := map[string]string{"application": keyringAppKey, "pc": pcID}
	var open, locked []dbus.ObjectPath
	if err := k.service().Call(secretsIface+"Service.SearchItems", 0, attributes).Store(&open, &locked); err != nil {
		return nil, err
	}
	if len(open) == 0 && len(locked) > 0 {
		if err := k.unlock(locked[0]); err != nil {
			return nil, err
		}
		open = locked
	}
	if len(open) > 0 {
		var s secretValue
		if err := conn.Object(secretsName, open[0]).Call(secretsIface+"Item.GetSecret", 0, k.session).Store(&s); err != nil {
			return nil, err
		}
		key, err := unb64(string(s.Value))
		if err != nil || len(key) != 32 {
			return nil, errors.New("the keyring entry is damaged")
		}
		return key, nil
	}
	return k.create(attributes)
}

func (k *keyring) create(attributes map[string]string) ([]byte, error) {
	var collection dbus.ObjectPath
	if err := k.service().Call(secretsIface+"Service.ReadAlias", 0, "default").Store(&collection); err != nil {
		return nil, err
	}
	if collection == "/" {
		var prompt dbus.ObjectPath
		properties := map[string]dbus.Variant{secretsIface + "Collection.Label": dbus.MakeVariant("Default keyring")}
		if err := k.service().Call(secretsIface+"Service.CreateCollection", 0, properties, "default").Store(&collection, &prompt); err != nil {
			return nil, err
		}
		if err := k.prompt(prompt); err != nil {
			return nil, err
		}
		if err := k.service().Call(secretsIface+"Service.ReadAlias", 0, "default").Store(&collection); err != nil || collection == "/" {
			return nil, errors.New("no default keyring")
		}
	}
	if err := k.unlock(collection); err != nil {
		return nil, err
	}
	key := randomBytes(32)
	properties := map[string]dbus.Variant{
		secretsIface + "Item.Label":      dbus.MakeVariant(appName + ": device keys"),
		secretsIface + "Item.Attributes": dbus.MakeVariant(attributes),
	}
	var item, prompt dbus.ObjectPath
	secret := secretValue{k.session, []byte{}, []byte(b64(key)), "text/plain; charset=utf8"}
	if err := k.conn.Object(secretsName, collection).Call(secretsIface+"Collection.CreateItem", 0, properties, secret, true).Store(&item, &prompt); err != nil {
		return nil, err
	}
	if err := k.prompt(prompt); err != nil {
		return nil, err
	}
	return key, nil
}

func (k *keyring) unlock(object dbus.ObjectPath) error {
	var unlocked []dbus.ObjectPath
	var prompt dbus.ObjectPath
	if err := k.service().Call(secretsIface+"Service.Unlock", 0, []dbus.ObjectPath{object}).Store(&unlocked, &prompt); err != nil {
		return err
	}
	return k.prompt(prompt)
}

// prompt lets the desktop ask for the keyring password and waits for the answer.
func (k *keyring) prompt(path dbus.ObjectPath) error {
	if path == "/" || path == "" {
		return nil
	}
	match := []dbus.MatchOption{dbus.WithMatchObjectPath(path), dbus.WithMatchInterface(secretsIface + "Prompt")}
	if err := k.conn.AddMatchSignal(match...); err != nil {
		return err
	}
	signals := make(chan *dbus.Signal, 8)
	k.conn.Signal(signals)
	logf("please unlock your keyring")
	if err := k.conn.Object(secretsName, path).Call(secretsIface+"Prompt.Prompt", 0, "").Err; err != nil {
		return err
	}
	timeout := time.After(keyringWait)
	for {
		select {
		case s := <-signals:
			if s == nil {
				return errors.New("the keyring went away")
			}
			if s.Path != path || len(s.Body) == 0 {
				continue
			}
			if dismissed, _ := s.Body[0].(bool); dismissed {
				return errors.New("the keyring stayed locked")
			}
			return nil
		case <-timeout:
			return errors.New("the keyring was not unlocked in time")
		}
	}
}

// notify shows a desktop notification; without a desktop it does nothing.
func notify(title, text string) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return
	}
	defer conn.Close()
	conn.Object("org.freedesktop.Notifications", "/org/freedesktop/Notifications").Call("org.freedesktop.Notifications.Notify", 0,
		appName, uint32(0), "trucksimgps-linux", title, text, []string{}, map[string]dbus.Variant{}, int32(15000))
}
