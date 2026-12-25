"""Stands in for the desktop's settings portal: dark mode is on, until SIGUSR1 sets "no preference", as GNOME does for light."""
from gi.repository import Gio, GLib
X='<node><interface name="org.freedesktop.portal.Settings"><method name="Read"><arg type="s" direction="in"/><arg type="s" direction="in"/><arg type="v" direction="out"/></method></interface></node>'
def call(c,s,p,i,m,a,inv):inv.return_value(GLib.Variant('(v)',(GLib.Variant('v',GLib.Variant('u',1)),)))
Gio.bus_own_name(Gio.BusType.SESSION,'org.freedesktop.portal.Desktop',0,lambda c,n:c.register_object('/org/freedesktop/portal/desktop',Gio.DBusNodeInfo.new_for_xml(X).interfaces[0],call,None,None),None,None)
def light():
    Gio.bus_get_sync(Gio.BusType.SESSION).emit_signal(None,'/org/freedesktop/portal/desktop','org.freedesktop.portal.Settings','SettingChanged',GLib.Variant('(ssv)',('org.freedesktop.appearance','color-scheme',GLib.Variant('u',0))))
    return True
GLib.unix_signal_add(0,10,light)
GLib.MainLoop().run()
