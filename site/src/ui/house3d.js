// A doll's house at night, open at the front. Every entity the automations
// use gets a small device in the room its name suggests, and replaying a
// trace makes the house act it out: lamps glow, fans spin, doors swing open.

import * as THREE from 'three';
import { OrbitControls } from 'three/examples/jsm/controls/OrbitControls.js';
import { el, prefersReducedMotion } from './dom.js';

const ROOMS = [
  { key: 'hall', words: ['hall', 'entry', 'stair', 'landing'], col: 1, row: 0 },
  { key: 'lounge', words: ['lounge', 'living', 'tv', 'remote', 'lamp', 'sofa'], col: 0, row: 0 },
  { key: 'kitchen', words: ['kitchen', 'kettle', 'oven', 'fridge', 'dining'], col: 2, row: 0 },
  { key: 'bedroom', words: ['bed', 'bedroom', 'nursery', 'kid'], col: 0, row: 1 },
  { key: 'bathroom', words: ['bath', 'shower', 'toilet', 'ensuite', 'humidity'], col: 1, row: 1 },
  { key: 'study', words: ['study', 'office', 'garage', 'laundry'], col: 2, row: 1 },
];
const OUTSIDE = ['porch', 'front', 'door', 'garden', 'yard', 'outside', 'gate', 'drive'];
const W = 2.2; // room width
const D = 2.0; // room depth
const H = 1.5; // room height

const COL = { wall: 0x4a3d63, floor: 0x33294a, trim: 0x54456b, ecto: 0x8ff0c4, lamp: 0xffc861, hex: 0xff7a86, dusk: 0xb9a3ff, off: 0x3a2e4c };

export function roomFor(id) {
  const name = id.split('.')[1] ?? id;
  if (OUTSIDE.some((w) => name.includes(w))) return 'outside';
  const r = ROOMS.find((room) => room.words.some((w) => name.includes(w)));
  return r ? r.key : 'study';
}

export function createHouse(host, { autoRotate = false, label = 'A doll’s house acting out the automations' } = {}) {
  let renderer;
  try {
    renderer = new THREE.WebGLRenderer({ antialias: true, alpha: true, powerPreference: 'low-power' });
  } catch {
    host.append(el('p', { class: 'stage-fallback', text: 'This browser cannot show the 3-D house (WebGL is off). The timeline shows the same story.' }));
    return { setEntities() {}, show() {}, dispose() {} };
  }
  renderer.setPixelRatio(Math.min(2, window.devicePixelRatio || 1));
  renderer.outputColorSpace = THREE.SRGBColorSpace;
  const canvas = renderer.domElement;
  canvas.classList.add('stage-canvas');
  canvas.setAttribute('role', 'img');
  canvas.setAttribute('aria-label', label);
  host.append(canvas);

  const scene = new THREE.Scene();
  const camera = new THREE.PerspectiveCamera(36, 1, 0.1, 80);
  camera.position.set(2.6, 2.9, 9.2);
  const controls = new OrbitControls(camera, canvas);
  controls.target.set(0, 1.35, 0);
  controls.enableDamping = true;
  controls.enablePan = false;
  controls.minDistance = 6;
  controls.maxDistance = 24;
  controls.minPolarAngle = 0.4;
  controls.maxPolarAngle = 1.5;
  controls.minAzimuthAngle = -1.2;
  controls.maxAzimuthAngle = 1.2;
  controls.autoRotate = autoRotate && !prefersReducedMotion();
  controls.autoRotateSpeed = 0.5;
  let touched = false;
  controls.addEventListener('start', () => { controls.autoRotate = false; touched = true; });

  const hemi = new THREE.HemisphereLight(0xcfc2ff, 0x2a2036, 2.6);
  scene.add(hemi);
  const moon = new THREE.DirectionalLight(0xe2e8ff, 1.8);
  moon.position.set(-3, 6, 9);
  scene.add(moon);

  buildShell(scene);
  const sky = buildSky(scene);
  const devices = new Group();
  scene.add(devices.root);
  let fans = [];
  let pulses = [];
  let entities = [];
  let disposed = false;

  function setEntities(list) {
    devices.clear();
    fans = [];
    pulses = [];
    entities = list;
    const perRoom = {};
    for (const ent of list) {
      if (ent.domain === 'sun') continue;
      const room = ent.domain === 'person' ? 'hall' : roomFor(ent.id);
      const k = perRoom[room] ?? 0;
      perRoom[room] = k + 1;
      const anchor = slot(room, k);
      const dev = makeDevice(ent, anchor);
      if (!dev) continue;
      devices.add(ent.id, dev);
      if (dev.userData.fan) fans.push(dev);
      if (dev.userData.pulse) pulses.push(dev);
    }
  }

  function show(values) {
    if (!values) return;
    for (const ent of entities) {
      const v = values[ent.id];
      if (ent.domain === 'sun') {
        sky.set(v === 'above_horizon');
        continue;
      }
      const dev = devices.get(ent.id);
      if (dev && v !== undefined) dev.userData.apply(v, ent);
    }
  }

  function resize() {
    const w = host.clientWidth || 320;
    const h = host.clientHeight || 260;
    renderer.setSize(w, h, false);
    camera.aspect = w / h;
    camera.updateProjectionMatrix();
    // Step back on tall, narrow screens so the whole house fits.
    if (!touched) {
      const dir = camera.position.clone().sub(controls.target).normalize();
      camera.position.copy(controls.target).add(dir.multiplyScalar(9.6 * Math.max(1, 1.5 / camera.aspect)));
    }
  }
  const ro = new ResizeObserver(resize);
  ro.observe(host);
  resize();
  let visible = true;
  const io = new IntersectionObserver((es) => { visible = es.some((e) => e.isIntersecting); });
  io.observe(host);
  const clock = new THREE.Clock();
  renderer.setAnimationLoop(() => {
    if (disposed || !visible) return;
    const dt = clock.getDelta();
    const t = clock.elapsedTime;
    for (const f of fans) if (f.userData.on) f.userData.rotor.rotation.z += dt * 9;
    for (const p of pulses) {
      const ring = p.userData.ring;
      if (p.userData.on) {
        const s = 1 + ((t * 1.4) % 1) * 1.6;
        ring.scale.setScalar(s);
        ring.material.opacity = 0.8 * (1 - ((t * 1.4) % 1));
      } else {
        ring.material.opacity = 0;
      }
    }
    controls.update();
    renderer.render(scene, camera);
  });

  function dispose() {
    disposed = true;
    renderer.setAnimationLoop(null);
    ro.disconnect();
    io.disconnect();
    controls.dispose();
    scene.traverse((o) => { o.geometry?.dispose(); o.material?.dispose?.(); });
    renderer.dispose();
  }

  return { setEntities, show, dispose };
}

class Group {
  constructor() { this.root = new THREE.Group(); this.map = new Map(); }
  add(id, obj) { this.root.add(obj); this.map.set(id, obj); }
  get(id) { return this.map.get(id); }
  clear() {
    this.root.traverse((o) => { if (o !== this.root) { o.geometry?.dispose(); o.material?.dispose?.(); } });
    this.root.clear();
    this.map.clear();
  }
}

// Room centres: three across, two storeys. The house is open at the front (+z).
function roomOrigin(room) {
  if (room === 'outside') return new THREE.Vector3(0, 0, D / 2 + 1.0);
  const r = ROOMS.find((x) => x.key === room);
  return new THREE.Vector3((r.col - 1) * W, r.row * H, 0);
}

function slot(room, k) {
  const o = roomOrigin(room);
  if (room === 'outside') return o.add(new THREE.Vector3(-2.4 + (k % 6) * 0.95, 0, Math.floor(k / 6) * 0.6));
  const spots = [[-0.6, -0.45], [0.55, -0.45], [-0.6, 0.35], [0.55, 0.35], [0, -0.1], [0, 0.6]];
  const [x, z] = spots[k % spots.length];
  return o.add(new THREE.Vector3(x, 0, z));
}

function buildShell(scene) {
  const wall = new THREE.MeshStandardMaterial({ color: COL.wall, roughness: 0.95 });
  const floor = new THREE.MeshStandardMaterial({ color: COL.floor, roughness: 1 });
  const trim = new THREE.LineBasicMaterial({ color: COL.trim });
  const width = 3 * W;
  const add = (geo, mat, x, y, z) => { const m = new THREE.Mesh(geo, mat); m.position.set(x, y, z); scene.add(m); return m; };
  // floors and ceilings
  for (let level = 0; level <= 2; level++) add(new THREE.BoxGeometry(width, 0.06, D), floor, 0, level * H, 0);
  // back wall and side walls
  add(new THREE.BoxGeometry(width, 2 * H, 0.06), wall, 0, H, -D / 2);
  add(new THREE.BoxGeometry(0.06, 2 * H, D), wall, -width / 2, H, 0);
  add(new THREE.BoxGeometry(0.06, 2 * H, D), wall, width / 2, H, 0);
  // inner partitions
  for (const x of [-W / 2, W / 2]) add(new THREE.BoxGeometry(0.04, 2 * H, D * 0.85), wall, x, H, -D * 0.075);
  // roof: a gable outline, kept open so the rooms stay visible
  const ridge = [new THREE.Vector3(-width / 2 - 0.2, 2 * H, D / 2), new THREE.Vector3(0, 2 * H + 1.1, D / 2), new THREE.Vector3(width / 2 + 0.2, 2 * H, D / 2)];
  scene.add(new THREE.Line(new THREE.BufferGeometry().setFromPoints(ridge), new THREE.LineBasicMaterial({ color: COL.dusk })));
  const back = ridge.map((v) => new THREE.Vector3(v.x, v.y, -D / 2));
  scene.add(new THREE.Line(new THREE.BufferGeometry().setFromPoints(back), trim));
  scene.add(new THREE.LineSegments(new THREE.BufferGeometry().setFromPoints([ridge[1], back[1]]), trim));
  // front outline of the open rooms
  const pts = [];
  for (let level = 0; level <= 2; level++) pts.push(new THREE.Vector3(-width / 2, level * H, D / 2), new THREE.Vector3(width / 2, level * H, D / 2));
  for (const x of [-width / 2, -W / 2, W / 2, width / 2]) pts.push(new THREE.Vector3(x, 0, D / 2), new THREE.Vector3(x, 2 * H, D / 2));
  scene.add(new THREE.LineSegments(new THREE.BufferGeometry().setFromPoints(pts), trim));
  // garden path
  add(new THREE.BoxGeometry(width + 1.2, 0.02, 2.4), new THREE.MeshStandardMaterial({ color: 0x15241f, roughness: 1 }), 0, -0.02, D / 2 + 1.2);
}

function buildSky(scene) {
  const pts = [];
  for (let i = 0; i < 160; i++) {
    const az = -1.2 + (i * 0.6180339 % 1) * 2.4;
    const el = 0.15 + ((i * 0.381966) % 1) * 0.9;
    pts.push(Math.sin(az) * 18 * Math.cos(el), 1 + 14 * Math.sin(el), -14 - Math.cos(az) * 4);
  }
  const stars = new THREE.Points(new THREE.BufferGeometry().setAttribute('position', new THREE.Float32BufferAttribute(pts, 3)),
    new THREE.PointsMaterial({ color: 0xd9d0ff, size: 0.09, transparent: true, opacity: 0.8 }));
  scene.add(stars);
  const sun = new THREE.Mesh(new THREE.SphereGeometry(0.35, 24, 16), new THREE.MeshBasicMaterial({ color: COL.lamp }));
  sun.position.set(5.5, 5.4, -5);
  sun.visible = false;
  scene.add(sun);
  return {
    set(day) {
      sun.visible = day;
      stars.material.opacity = day ? 0.1 : 0.8;
    },
  };
}

function glowMat(color) {
  return new THREE.MeshStandardMaterial({ color: 0x3a2e4c, emissive: color, emissiveIntensity: 0, roughness: 0.4 });
}

function makeDevice(ent, at) {
  const g = new THREE.Group();
  g.position.copy(at);
  const d = ent.domain;
  if (d === 'light') {
    const cord = new THREE.Mesh(new THREE.CylinderGeometry(0.01, 0.01, 0.35, 6), new THREE.MeshBasicMaterial({ color: COL.trim }));
    cord.position.y = H - 0.2;
    const bulbMat = glowMat(COL.lamp);
    const bulb = new THREE.Mesh(new THREE.SphereGeometry(0.11, 20, 14), bulbMat);
    bulb.position.y = H - 0.42;
    const halo = new THREE.Mesh(new THREE.SphereGeometry(0.34, 20, 14), new THREE.MeshBasicMaterial({ color: COL.lamp, transparent: true, opacity: 0, depthWrite: false }));
    halo.position.copy(bulb.position);
    const pool = new THREE.Mesh(new THREE.CircleGeometry(0.55, 32), new THREE.MeshBasicMaterial({ color: COL.lamp, transparent: true, opacity: 0, depthWrite: false }));
    pool.rotation.x = -Math.PI / 2;
    pool.position.y = 0.04;
    g.add(cord, bulb, halo, pool);
    g.userData.apply = (v) => {
      const on = v === 'on';
      bulbMat.emissiveIntensity = on ? 2.2 : 0;
      bulbMat.color.setHex(on ? COL.lamp : COL.off);
      halo.material.opacity = on ? 0.22 : 0;
      pool.material.opacity = on ? 0.18 : 0;
    };
  } else if (d === 'switch' || d === 'input_boolean') {
    const mat = glowMat(COL.ecto);
    const box = new THREE.Mesh(new THREE.BoxGeometry(0.28, 0.22, 0.22), mat);
    box.position.y = 0.13;
    g.add(box);
    g.userData.apply = (v) => { mat.emissiveIntensity = v === 'on' ? 1.6 : 0; mat.color.setHex(v === 'on' ? COL.ecto : COL.off); };
  } else if (d === 'fan') {
    const hub = new THREE.Mesh(new THREE.CylinderGeometry(0.05, 0.05, 0.08, 12), new THREE.MeshStandardMaterial({ color: COL.trim }));
    hub.rotation.x = Math.PI / 2;
    const rotor = new THREE.Group();
    const bladeMat = new THREE.MeshStandardMaterial({ color: COL.dusk, roughness: 0.5 });
    for (let i = 0; i < 3; i++) {
      const b = new THREE.Mesh(new THREE.BoxGeometry(0.06, 0.3, 0.01), bladeMat);
      b.position.y = 0.16;
      const arm = new THREE.Group();
      arm.rotation.z = (i * 2 * Math.PI) / 3;
      arm.add(b);
      rotor.add(arm);
    }
    const mount = new THREE.Group();
    mount.position.set(0, H * 0.7, -D / 2 + 0.6 - at.z);
    mount.add(hub, rotor);
    g.add(mount);
    g.userData.fan = true;
    g.userData.rotor = rotor;
    g.userData.apply = (v) => { g.userData.on = v === 'on'; bladeMat.color.setHex(v === 'on' ? COL.ecto : COL.dusk); };
  } else if (d === 'lock') {
    const frame = new THREE.Mesh(new THREE.BoxGeometry(0.62, 1.12, 0.05), new THREE.MeshStandardMaterial({ color: COL.trim }));
    frame.position.set(0, 0.56, 0);
    const hinge = new THREE.Group();
    hinge.position.set(-0.27, 0, 0.04);
    const doorMat = new THREE.MeshStandardMaterial({ color: 0x5b4a7a, roughness: 0.7 });
    const door = new THREE.Mesh(new THREE.BoxGeometry(0.54, 1.04, 0.04), doorMat);
    door.position.set(0.27, 0.54, 0);
    const knobMat = glowMat(COL.ecto);
    const knob = new THREE.Mesh(new THREE.SphereGeometry(0.04, 12, 8), knobMat);
    knob.position.set(0.47, 0.55, 0.04);
    hinge.add(door, knob);
    g.add(frame, hinge);
    g.userData.apply = (v) => {
      const open = v === 'unlocked';
      hinge.rotation.y = open ? -0.9 : 0;
      knobMat.emissive.setHex(open ? COL.hex : COL.ecto);
      knobMat.emissiveIntensity = 1.8;
    };
  } else if (d === 'cover') {
    const blindMat = new THREE.MeshStandardMaterial({ color: COL.dusk, roughness: 0.8 });
    const blind = new THREE.Mesh(new THREE.BoxGeometry(0.7, 1, 0.02), blindMat);
    blind.position.set(0, 0.9, -D / 2 + 0.06 - at.z);
    g.add(blind);
    g.userData.apply = (v) => { const open = v === 'open'; blind.scale.y = open ? 0.15 : 1; blind.position.y = open ? 1.32 : 0.9; };
  } else if (d === 'binary_sensor') {
    const puck = new THREE.Mesh(new THREE.CylinderGeometry(0.09, 0.09, 0.05, 20), new THREE.MeshStandardMaterial({ color: COL.trim }));
    puck.position.y = H - 0.05;
    const ring = new THREE.Mesh(new THREE.RingGeometry(0.12, 0.15, 32), new THREE.MeshBasicMaterial({ color: COL.ecto, transparent: true, opacity: 0, side: THREE.DoubleSide, depthWrite: false }));
    ring.rotation.x = Math.PI / 2;
    ring.position.y = H - 0.09;
    g.add(puck, ring);
    g.userData.pulse = true;
    g.userData.ring = ring;
    g.userData.apply = (v) => { g.userData.on = v === 'on'; };
  } else if (d === 'sensor') {
    const tube = new THREE.Mesh(new THREE.CylinderGeometry(0.05, 0.05, 0.6, 12), new THREE.MeshStandardMaterial({ color: COL.off, transparent: true, opacity: 0.6 }));
    tube.position.y = 0.4;
    const fillMat = new THREE.MeshStandardMaterial({ color: COL.dusk, emissive: COL.dusk, emissiveIntensity: 0.6 });
    const fill = new THREE.Mesh(new THREE.CylinderGeometry(0.035, 0.035, 0.58, 12), fillMat);
    fill.position.y = 0.4;
    g.add(tube, fill);
    g.userData.apply = (v, e) => {
      const i = Math.max(0, e.values.indexOf(v));
      const f = (i + 1) / Math.max(1, e.values.length);
      fill.scale.y = f;
      fill.position.y = 0.11 + 0.29 * f;
      fillMat.emissive.setHex(i === e.values.length - 1 && e.values.length > 1 ? COL.hex : COL.dusk);
    };
  } else if (d === 'person') {
    const mat = new THREE.MeshStandardMaterial({ color: COL.ecto, emissive: COL.ecto, emissiveIntensity: 0.35 });
    const body = new THREE.Mesh(new THREE.CapsuleGeometry(0.12, 0.34, 6, 12), mat);
    body.position.y = 0.3;
    const head = new THREE.Mesh(new THREE.SphereGeometry(0.1, 16, 12), mat);
    head.position.y = 0.64;
    const fig = new THREE.Group();
    fig.add(body, head);
    g.add(fig);
    const home = new THREE.Vector3(0, 0, 0);
    const away = new THREE.Vector3(0, 0, D / 2 + 1.9 - at.z);
    g.userData.apply = (v) => {
      const isHome = v === 'home';
      fig.position.copy(isHome ? home : away);
      mat.opacity = isHome ? 1 : 0.45;
      mat.transparent = !isHome;
    };
  } else {
    return null;
  }
  return g;
}
