// 新版接管时只清理本站曾使用的两组媒体缓存，保留应用外壳。
self.addEventListener('activate', (event) => {
  event.waitUntil(Promise.all([caches.delete('media-cover'), caches.delete('media-lyrics')]));
});
