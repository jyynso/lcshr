let currentIndex = 0;
  let zoomed = false;

  const lbImg = document.getElementById('lightbox-img');
  lbImg.addEventListener('dblclick', () => {
    zoomed = !zoomed;
    lbImg.classList.toggle('zoomed', zoomed);
  });
  lbImg.addEventListener('wheel', (e) => {
    e.preventDefault();
    const scale = e.deltaY < 0 ? 1.1 : 0.9;
    const current = lbImg.style.transform.match(/scale\(([\d.]+)\)/);
    const newScale = Math.max(1, (current ? parseFloat(current[1]) : 1) * scale);
    lbImg.style.transform = 'scale(' + newScale + ')';
  });

  function applyTheme(theme) {
    document.documentElement.setAttribute('data-theme', theme);
    document.getElementById('theme-toggle').textContent = theme === 'light' ? "Switch to Dark" : "Switch to light";
  }
  function toggleTheme() {
    const current = document.documentElement.getAttribute('data-theme') === 'light' ? 'light' : 'dark';
    const next = current === 'light' ? 'dark' : 'light';
    localStorage.setItem('theme', next);
    applyTheme(next);
  }
  applyTheme(localStorage.getItem('theme') || 'dark');
  
  function openLightbox(name) {
    currentIndex = items.findIndex(i => i.name === name);
    updateImage();
    document.getElementById('lightbox').classList.add('open');
		document.body.classList.add('lightbox-open');
  }
  function closeLightbox() {
    document.getElementById('lightbox').classList.remove('open');
    document.getElementById('lightbox-video').pause();
		document.body.classList.remove('lightbox-open');
  }

  function resetZoom() {
    zoomed = false;
    lbImg.classList.remove('zoomed');
    lbImg.style.transform = '';
  }

  function updateImage() {
    const item = items[currentIndex];
    const vid = document.getElementById('lightbox-video');
    resetZoom();
    vid.pause();
    vid.removeAttribute('src');
    vid.load();
    if (item.video) {
      lbImg.style.display = 'none';
      vid.style.display = 'block';
      vid.src = encodeURIComponent(item.name);
      vid.play().catch(() => {});
    } else {
      vid.style.display = 'none';
      lbImg.style.display = 'block';
      lbImg.src = encodeURIComponent(item.name);
    }
    document.getElementById('lightbox-name').textContent = item.name;
  }

  function navigate(dir) {
    currentIndex = (currentIndex + dir + items.length) % items.length;
    updateImage();
  }

  document.addEventListener('keydown', (e) => {
    if (!document.getElementById('lightbox').classList.contains('open')) return;
    if (e.key === 'ArrowRight') navigate(1);
    if (e.key === 'ArrowLeft') navigate(-1);
    if (e.key === 'Escape') closeLightbox();
  });

  let touchStartX = 0;
  const lb = document.getElementById('lightbox');
  lb.addEventListener('touchstart', (e) => {
    touchStartX = e.target.closest('video') ? null : e.changedTouches[0].screenX;
  });
  lb.addEventListener('touchend', (e) => {
    if (touchStartX === null) return;
    const dx = e.changedTouches[0].screenX - touchStartX;
    if (Math.abs(dx) > 50) navigate(dx < 0 ? 1 : -1);
  });