(() => {
  const $ = (id) => document.getElementById(id);
  const root = document.documentElement;
  const main = document.querySelector('main');
  const lb = $('lightbox'), img = $('lb-img'), vid = $('lb-vid');
  let i = 0, z = 1, sx = null;

  // theme (icon swaps in CSS)
  $('theme').onclick = () => {
    const t = root.dataset.theme === 'light' ? 'dark' : 'light';
    root.dataset.theme = t;
    try { localStorage.setItem('theme', t); } catch (e) {}
  };

  // view: grid or list (icon swaps in CSS, choice is remembered)
  const viewBtn = $('view');
  const syncView = () => {
    viewBtn.setAttribute('aria-label',
      root.dataset.view === 'list' ? 'Switch to grid view' : 'Switch to list view');
  };
  syncView();
  viewBtn.onclick = () => {
    const v = root.dataset.view === 'list' ? 'grid' : 'list';
    root.dataset.view = v;
    syncView();
    try { localStorage.setItem('view', v); } catch (e) {}
  };

  // show the current folder at the end of long breadcrumbs
  const crumbs = document.querySelector('.crumbs');
  crumbs.scrollLeft = crumbs.scrollWidth;

  // open lightbox (plain links still work with ctrl/cmd/shift-click)
  main.addEventListener('click', (e) => {
    const a = e.target.closest('a[data-n]');
    if (!a || e.ctrlKey || e.metaKey || e.shiftKey) return;
    e.preventDefault();
    i = items.findIndex((m) => m.name === a.dataset.n);
    lb.classList.add('open');
    root.classList.add('lb-open');
    show();
    lb.querySelector('.lb-close').focus();
  });

  function close() {
    lb.classList.remove('open');
    root.classList.remove('lb-open');
    // free decoded image / video buffers
    vid.pause(); vid.removeAttribute('src'); vid.load();
    img.removeAttribute('src');
    // focus the tile last viewed so the grid scrolls to it
    const name = items[i].name;
    [...main.querySelectorAll('a[data-n]')].find((t) => t.dataset.n === name)?.focus();
  }

  function show() {
    const m = items[i];
    z = 1; img.style.transform = ''; img.classList.remove('zoomed');
    vid.pause(); vid.removeAttribute('src'); vid.load();
    if (m.video) {
      img.hidden = true; img.removeAttribute('src');
      vid.hidden = false; vid.src = encodeURIComponent(m.name);
      vid.play().catch(() => {});
    } else {
      vid.hidden = true;
      img.hidden = false; img.src = encodeURIComponent(m.name);
    }
    $('lb-name').textContent = m.name;
    $('lb-count').textContent = (i + 1) + ' / ' + items.length;
    const n = items[(i + 1) % items.length];
    if (!n.video) new Image().src = encodeURIComponent(n.name); // preload next only
  }

  const go = (d) => { i = (i + d + items.length) % items.length; show(); };

  lb.addEventListener('click', (e) => {
    const a = e.target.closest('[data-a]')?.dataset.a;
    if (a === 'close' || e.target === lb) close();
    else if (a) go(a === 'next' ? 1 : -1);
  });

  document.addEventListener('keydown', (e) => {
    if (!lb.classList.contains('open')) return;
    if (e.key === 'Escape') close();
    else if (e.key === 'ArrowRight') go(1);
    else if (e.key === 'ArrowLeft') go(-1);
  });

  // zoom toward the cursor (dblclick or wheel)
  function zoom(s, e) {
    if (z === 1 && s > 1) {
      const r = img.getBoundingClientRect();
      img.style.transformOrigin = (e.clientX - r.left) + 'px ' + (e.clientY - r.top) + 'px';
    }
    z = Math.min(6, Math.max(1, s));
    img.style.transform = z > 1 ? 'scale(' + z + ')' : '';
    img.classList.toggle('zoomed', z > 1);
  }
  img.addEventListener('dblclick', (e) => zoom(z > 1 ? 1 : 2.5, e));
  img.addEventListener('wheel', (e) => {
    e.preventDefault();
    zoom(z * (e.deltaY < 0 ? 1.15 : 1 / 1.15), e);
  }, { passive: false });

  // swipe to navigate (off while zoomed, on video, or multi-touch)
  lb.addEventListener('touchstart', (e) => {
    sx = (e.target.closest('video') || z > 1 || e.touches.length > 1) ? null : e.changedTouches[0].clientX;
  }, { passive: true });
  lb.addEventListener('touchend', (e) => {
    if (sx === null) return;
    const dx = e.changedTouches[0].clientX - sx;
    if (Math.abs(dx) > 50) go(dx < 0 ? 1 : -1);
  }, { passive: true });
})();