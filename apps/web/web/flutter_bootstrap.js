{{flutter_js}}
{{flutter_build_config}}

// Without this file Flutter also passes settings for a service worker. It then
// replaces any worker it finds for this address by one that reloads all open
// pages and removes itself, also that of the motion pages (motion-offline.js).
_flutter.loader.load();
