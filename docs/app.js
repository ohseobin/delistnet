/* ==========================================================================
   DelistNet — official site script
   - Live GitHub Releases lookup for both platform assets (DelistNet-Setup.exe
     and DelistNet.apk) with a static v0.4.0 fallback and /releases/latest links
   - Copyable SHA-256 checksums, one per platform
   - Header scroll state, scroll-spy, and scroll reveal
   No dependencies. No trackers. No cookies.
   ========================================================================== */

(() => {
  'use strict';

  const REPO = 'ohseobin/delistnet';
  const API_URL = `https://api.github.com/repos/${REPO}/releases/latest`;
  const RELEASES_URL = `https://github.com/${REPO}/releases/latest`;

  // Static fallback so the page works offline and when the API is rate-limited.
  const FALLBACK = {
    version: 'v0.4.0',
    name: 'DelistNet v0.4.0',
    publishedAt: '2026-12-30T10:57:52Z',
    windows: {
      size: 0,
      sha256: '',
      url: `https://github.com/${REPO}/releases/latest`,
    },
    mac: { size: 0, sha256: '', url: `https://github.com/${REPO}/releases/latest` },
    android: {
      size: 0,
      sha256: '',
      url: `https://github.com/${REPO}/releases/latest`,
    },
  };

  const PLATFORMS = ['windows', 'android', 'mac'];
  const ASSET_PATTERNS = {
    windows: /^DelistNet-Setup\.exe$/i,
    android: /^DelistNet\.apk$/i,
    mac: /^DelistNet-mac\.zip$/i,
  };
  const ASSET_NAMES = {
    windows: 'DelistNet-Setup.exe',
    android: 'DelistNet.apk',
    mac: 'DelistNet-mac.zip',
  };

  const release = {
    version: FALLBACK.version,
    name: FALLBACK.name,
    publishedAt: FALLBACK.publishedAt,
    windows: { ...FALLBACK.windows, version: FALLBACK.version },
    android: { ...FALLBACK.android, version: FALLBACK.version },
    mac: { ...FALLBACK.mac, version: FALLBACK.version },
  };

  const $ = (sel, root = document) => root.querySelector(sel);
  const $$ = (sel, root = document) => Array.from(root.querySelectorAll(sel));

  const reduceMotion = window.matchMedia
    ? window.matchMedia('(prefers-reduced-motion: reduce)')
    : { matches: false };

  /* ------------------------------------------------------------------
     GitHub Releases integration
     ------------------------------------------------------------------ */

  function formatSize(bytes) {
    if (!Number.isFinite(bytes) || bytes <= 0) return '';
    return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
  }

  function compareVersions(a, b) {
    const parse = (v) => String(v).replace(/^v/i, '').split(/[.-]/).map((n) => parseInt(n, 10) || 0);
    const pa = parse(a);
    const pb = parse(b);
    const len = Math.max(pa.length, pb.length);
    for (let i = 0; i < len; i += 1) {
      const diff = (pa[i] || 0) - (pb[i] || 0);
      if (diff !== 0) return diff;
    }
    return 0;
  }

  function isSafeReleaseUrl(raw) {
    try {
      const url = new URL(raw);
      return (
        url.protocol === 'https:' &&
        url.hostname === 'github.com' &&
        url.pathname.toLowerCase().startsWith(`/${REPO.toLowerCase()}/`)
      );
    } catch (_) {
      return false;
    }
  }

  function assetFrom(assets, platform, tag) {
    const pattern = ASSET_PATTERNS[platform];
    const asset = assets.find((a) => a && typeof a.name === 'string' && pattern.test(a.name));
    if (!asset || !isSafeReleaseUrl(asset.browser_download_url)) return null;

    let sha256 = '';
    if (typeof asset.digest === 'string' && /^sha256:[0-9a-f]{64}$/i.test(asset.digest)) {
      sha256 = asset.digest.slice('sha256:'.length).toLowerCase();
    } else if (tag === FALLBACK.version) {
      sha256 = FALLBACK[platform].sha256;
    }

    return {
      version: tag,
      size: Number(asset.size) || 0,
      sha256,
      url: asset.browser_download_url,
    };
  }

  function normalizeRelease(api) {
    if (!api || typeof api !== 'object' || api.draft || api.prerelease) return null;
    const tag = String(api.tag_name || '').trim();
    if (!/^v\d+(\.\d+)*([-.][0-9A-Za-z.-]+)?$/.test(tag)) return null;

    const assets = Array.isArray(api.assets) ? api.assets : [];
    const windows = assetFrom(assets, 'windows', tag);
    const android = assetFrom(assets, 'android', tag);
    const mac = assetFrom(assets, 'mac', tag);
    if (!windows && !android) return null;

    return {
      version: tag,
      name: typeof api.name === 'string' && api.name.trim() ? api.name.trim() : tag,
      publishedAt: typeof api.published_at === 'string' ? api.published_at : '',
      windows,
      android,
      mac,
    };
  }

  function applyPlatform(platform, data) {
    // Without a matching asset the button keeps working via the Releases page.
    $$(`[data-download-${platform}]`).forEach((a) => { a.href = data ? data.url : RELEASES_URL; });
    if (!data) return;

    if (data.version) {
      $$(`[data-version-${platform}]`).forEach((el) => { el.textContent = data.version; });
    }

    const sizeText = formatSize(data.size);
    if (sizeText) $$(`[data-size-${platform}]`).forEach((el) => { el.textContent = sizeText; });

    const hasSha = Boolean(data.sha256);
    $$(`[data-sha-${platform}]`).forEach((el) => {
      el.textContent = hasSha ? data.sha256 : 'Not published yet';
    });
    $$(`[data-copy="${platform}"]`).forEach((btn) => {
      btn.disabled = !hasSha;
      btn.setAttribute(
        'aria-label',
        hasSha
          ? `Copy SHA-256 checksum of ${ASSET_NAMES[platform]} (${data.version || release.version})`
          : 'No checksum published yet'
      );
    });
  }

  function applyRelease(rel) {
    release.version = rel.version;
    release.name = rel.name || rel.version;
    if (rel.publishedAt) release.publishedAt = rel.publishedAt;

    $$('[data-version]').forEach((el) => { el.textContent = release.version; });

    PLATFORMS.forEach((platform) => {
      if (rel[platform]) release[platform] = { ...rel[platform] };
      applyPlatform(platform, rel[platform] || null);
    });
  }

  function prependReleaseNote(rel) {
    const list = $('#release-list');
    if (!list || compareVersions(rel.version, FALLBACK.version) <= 0) return;
    if ($(`[data-release="${rel.version}"]`, list)) return;

    $$('[data-latest-badge]', list).forEach((badge) => badge.remove());

    const article = document.createElement('article');
    article.className = 'release in';
    article.dataset.release = rel.version;

    const meta = document.createElement('div');
    meta.className = 'release-meta';
    const tag = document.createElement('span');
    tag.className = 'release-tag';
    tag.textContent = rel.version;
    const badge = document.createElement('span');
    badge.className = 'release-badge';
    badge.textContent = 'Latest';
    meta.append(tag, badge);
    if (rel.publishedAt) {
      const date = new Date(rel.publishedAt);
      if (!Number.isNaN(date.getTime())) {
        const time = document.createElement('time');
        const iso = date.toISOString().slice(0, 10);
        time.dateTime = iso;
        time.textContent = iso;
        meta.append(time);
      }
    }

    const body = document.createElement('div');
    body.className = 'release-body';
    const heading = document.createElement('h3');
    heading.textContent = rel.name.replace(/^DelistNet\s+/i, '') || rel.version;
    const text = document.createElement('p');
    text.textContent = 'New release published on GitHub. See the release notes for details.';
    body.append(heading, text);

    const link = document.createElement('a');
    link.className = 'release-link';
    link.href = `https://github.com/${REPO}/releases/tag/${encodeURIComponent(rel.version)}`;
    link.target = '_blank';
    link.rel = 'noopener';
    link.textContent = 'Release notes';

    article.append(meta, body, link);
    list.prepend(article);
  }

  async function loadLatestRelease() {
    if (typeof fetch !== 'function') return;
    const controller = new AbortController();
    const timer = setTimeout(() => controller.abort(), 6000);
    try {
      const res = await fetch(API_URL, {
        headers: { Accept: 'application/vnd.github+json' },
        signal: controller.signal,
        cache: 'no-store',
      });
      if (!res.ok) return;
      const rel = normalizeRelease(await res.json());
      if (!rel) return;
      if (compareVersions(rel.version, FALLBACK.version) >= 0) {
        applyRelease(rel);
        prependReleaseNote(rel);
      }
    } catch (_) {
      /* Offline or rate-limited — the static v0.4.0 fallback stays in place. */
    } finally {
      clearTimeout(timer);
    }
  }

  /* ------------------------------------------------------------------
     Copy SHA-256 checksum
     ------------------------------------------------------------------ */

  async function copyText(text) {
    if (navigator.clipboard && window.isSecureContext) {
      try {
        await navigator.clipboard.writeText(text);
        return true;
      } catch (_) { /* fall through to legacy path */ }
    }
    try {
      const area = document.createElement('textarea');
      area.value = text;
      area.setAttribute('readonly', '');
      area.style.position = 'fixed';
      area.style.top = '0';
      area.style.left = '0';
      area.style.opacity = '0';
      document.body.appendChild(area);
      area.select();
      const ok = document.execCommand('copy');
      area.remove();
      return ok;
    } catch (_) {
      return false;
    }
  }

  function initCopy() {
    const live = $('#copy-live');
    $$('[data-copy]').forEach((btn) => {
      const platform = btn.getAttribute('data-copy');
      let resetTimer = 0;
      const label = $('.copy-label', btn);
      btn.addEventListener('click', async () => {
        const entry = release[platform];
        if (!entry || !entry.sha256) return;
        const ok = await copyText(entry.sha256);
        btn.classList.toggle('copied', ok);
        if (label) label.textContent = ok ? 'Copied!' : 'Ctrl+C';
        if (live) {
          live.textContent = ok
            ? `SHA-256 checksum of ${ASSET_NAMES[platform]} copied to clipboard.`
            : 'Copy failed. Select the checksum and copy it manually.';
        }
        clearTimeout(resetTimer);
        resetTimer = setTimeout(() => {
          btn.classList.remove('copied');
          if (label) label.textContent = 'Copy';
          if (live) live.textContent = '';
        }, 1800);
      });
    });
  }

  /* ------------------------------------------------------------------
     Header state, scroll-spy, reveal
     ------------------------------------------------------------------ */

  function initHeader() {
    const header = $('#site-header');
    if (!header) return;
    const onScroll = () => header.classList.toggle('scrolled', window.scrollY > 8);
    onScroll();
    window.addEventListener('scroll', onScroll, { passive: true });
  }

  function initScrollSpy() {
    const links = $$('.nav a[data-nav]');
    if (!links.length) return;
    const pairs = links
      .map((link) => ({ link, section: document.getElementById(link.dataset.nav) }))
      .filter((p) => p.section);
    if (!pairs.length) return;

    let ticking = false;
    const update = () => {
      ticking = false;
      const probe = window.scrollY + window.innerHeight * 0.35;
      let current = null;
      let bestTop = -Infinity;
      pairs.forEach((p) => {
        const top = p.section.getBoundingClientRect().top + window.scrollY;
        if (top <= probe && top > bestTop) {
          bestTop = top;
          current = p;
        }
      });
      pairs.forEach((p) => {
        const on = current === p;
        p.link.classList.toggle('active', on);
        if (on) p.link.setAttribute('aria-current', 'location');
        else p.link.removeAttribute('aria-current');
      });
    };
    const onScroll = () => {
      if (ticking) return;
      ticking = true;
      requestAnimationFrame(update);
    };
    update();
    window.addEventListener('scroll', onScroll, { passive: true });
    window.addEventListener('resize', onScroll);
  }

  function initReveal() {
    const items = $$('.reveal');
    if (!items.length) return;
    if (reduceMotion.matches || !('IntersectionObserver' in window)) {
      items.forEach((el) => el.classList.add('in'));
      document.documentElement.classList.remove('js-animate');
      return;
    }
    const io = new IntersectionObserver((entries, observer) => {
      entries.forEach((entry) => {
        if (!entry.isIntersecting) return;
        entry.target.classList.add('in');
        observer.unobserve(entry.target);
      });
    }, { rootMargin: '0px 0px -6% 0px', threshold: 0.08 });
    items.forEach((el) => io.observe(el));
  }

  /* ------------------------------------------------------------------
     Boot
     ------------------------------------------------------------------ */

  initCopy();
  initHeader();
  initScrollSpy();
  initReveal();
  loadLatestRelease();
})();
