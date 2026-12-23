import { BONES, bodyMesh } from './motion-body.js';

/**
 * A small WebGL2 renderer for exactly one figure on a floor. A general 3D
 * library would be ten times larger than the page and the movement together.
 */

export const COMMON = `#version 300 es
precision highp float;
vec3 toScreen(vec3 c) { return pow(clamp(c / (c * 0.55 + 0.62), 0.0, 1.0), vec3(1.0 / 2.2)); }
`;
export const SKIN = `
layout(location = 0) in vec3 position;
layout(location = 1) in vec3 normal;
layout(location = 2) in uvec4 bones;
layout(location = 3) in vec4 weights;
layout(location = 4) in vec2 trait;
uniform vec4 pose[${BONES.length * 3}];
uniform float known[${BONES.length}];
void skin(out vec3 p, out vec3 n, out float support) {
  vec4 a = vec4(0.0), b = vec4(0.0), c = vec4(0.0);
  support = 0.0;
  for (int i = 0; i < 4; i++) {
    int k = int(bones[i]);
    a += pose[k * 3] * weights[i]; b += pose[k * 3 + 1] * weights[i]; c += pose[k * 3 + 2] * weights[i];
    support += known[k] * weights[i];
  }
  vec4 q = vec4(position, 1.0);
  p = vec3(dot(a, q), dot(b, q), dot(c, q));
  n = normalize(vec3(dot(a.xyz, normal), dot(b.xyz, normal), dot(c.xyz, normal)));
}
`;

// Parts that were not measured are hatched, never drawn like measured ones. The
// support of a part comes from supportOf; it fades from one part to the next.
const BODY = [`${COMMON}${SKIN}
uniform mat4 view;
out vec3 place; out vec3 facing; out vec2 look; out float support;
void main() { skin(place, facing, support); look = trait; gl_Position = view * vec4(place, 1.0); }`,
`${COMMON}
in vec3 place; in vec3 facing; in vec2 look; in float support;
uniform vec3 eye; uniform vec3 left; uniform vec3 right; uniform vec3 base;
out vec4 color;
void main() {
  if (support < 0.25) discard;
  bool guessed = support < 0.75;
  if (guessed && mod(gl_FragCoord.x + gl_FragCoord.y, 9.0) < 5.0) discard;
  vec3 n = normalize(facing), toEye = normalize(eye - place);
  if (!gl_FrontFacing) n = -n;
  vec3 tint = mix(base, look.x > 0.0 ? left : right, abs(look.x));
  vec3 key = normalize(vec3(0.45, 0.35, 0.9)), fill = normalize(vec3(-0.6, -0.5, 0.35));
  float crease = mix(0.45, 1.0, look.y), wrap = max((dot(n, key) + 0.35) / 1.35, 0.0);
  float rim = pow(1.0 - max(dot(n, toEye), 0.0), 3.0);
  float shine = pow(max(dot(n, normalize(key + toEye)), 0.0), 42.0) * 0.22;
  vec3 light = vec3(1.05, 0.99, 0.92) * wrap * wrap * 1.05 + vec3(0.42, 0.50, 0.62) * max(dot(n, fill), 0.0) * 0.30 + mix(vec3(0.07, 0.065, 0.06), vec3(0.24, 0.26, 0.30), n.z * 0.5 + 0.5);
  vec3 c = tint * light * crease + shine + rim * vec3(0.50, 0.58, 0.70) * 0.42 * crease;
  color = vec4(toScreen(guessed ? mix(c, vec3(0.5), 0.35) : c), 1.0);
}`];

// The shadow is the figure flattened onto the floor along the light, drawn into
// a small picture whose value is the height of the part that casts it. Parts high
// above the floor cast a wider and paler shadow.
const SHADOW = [`${COMMON}${SKIN}
uniform vec3 area;
out float high; out float support;
void main() {
  vec3 p, n;
  skin(p, n, support);
  high = p.z;
  vec2 q = p.xy - p.z * vec2(0.34, 0.26);
  gl_Position = vec4((q - area.xy) / area.z, clamp(p.z * 0.4 - 0.9, -1.0, 1.0), 1.0);
}`, `${COMMON}
in float high; in float support;
out vec4 color;
void main() { if (support < 0.25) discard; color = vec4(1.0, clamp(high * 0.5, 0.0, 1.0), 0.0, 1.0); }`];

const FLOOR = [`${COMMON}
layout(location = 0) in vec2 corner;
uniform mat4 view; uniform vec3 area;
out vec2 place;
void main() { place = area.xy + corner * 9.0; gl_Position = view * vec4(place, 0.0, 1.0); }`, `${COMMON}
in vec2 place;
uniform vec3 area; uniform sampler2D shadow; uniform vec3 back;
out vec4 color;
float grid(vec2 p, float every, float width) {
  vec2 q = p / every, w = fwidth(q) * width, d = abs(fract(q - 0.5) - 0.5);
  vec2 line = smoothstep(w, vec2(0.0), d) * clamp(1.4 - w * 2.0, 0.0, 1.0);
  return max(line.x, line.y);
}
void main() {
  vec2 q = (place - area.xy) / area.z * 0.5 + 0.5;
  float dark = 0.0, total = 0.0;
  for (int x = -3; x <= 3; x++) for (int y = -3; y <= 3; y++) {
    vec2 o = vec2(x, y), s = textureLod(shadow, q + o * 0.0038, 1.0).rg;
    float w = exp(-dot(o, o) * 0.16);
    dark += w * s.r * mix(1.0, 0.45, s.g); total += w;
  }
  bool inside = all(greaterThan(q, vec2(0.01))) && all(lessThan(q, vec2(0.99)));
  float fade = smoothstep(7.5, 1.2, length(place - area.xy));
  float lines = grid(place, 0.5, 1.1) * 0.10 + grid(place, 1.0, 1.3) * 0.13;
  float pool = exp(-dot(place - area.xy, place - area.xy) * 0.16);
  vec3 c = vec3(0.011, 0.0105, 0.012) + pool * vec3(0.022, 0.020, 0.021) + lines * vec3(0.16, 0.145, 0.13) * (0.35 + 0.65 * pool);
  c *= 1.0 - (inside ? dark / total : 0.0) * 0.86;
  color = vec4(mix(back, toScreen(c), fade), 1.0);
}`];

const TRAIL = [`${COMMON}
layout(location = 0) in vec3 from; layout(location = 1) in vec3 to; layout(location = 2) in vec2 corner; layout(location = 3) in vec2 mark;
uniform mat4 view; uniform vec2 screen; uniform float wide;
out float old; out float across; out float dash;
void main() {
  vec4 a = view * vec4(from, 1.0), b = view * vec4(to, 1.0), p = corner.x < 0.5 ? a : b;
  vec2 d = (b.xy / b.w - a.xy / a.w) * screen, n = length(d) > 1e-4 ? normalize(vec2(-d.y, d.x)) : vec2(0.0, 1.0);
  p.xy += n * corner.y * wide / screen * p.w;
  old = mark.x; dash = mark.y; across = corner.y;
  gl_Position = p;
}`, `${COMMON}
in float old; in float across; in float dash;
uniform vec3 tint;
out vec4 color;
void main() {
  if (fract(dash) > 0.5) discard;
  float a = (1.0 - old) * smoothstep(1.0, 0.55, abs(across));
  color = vec4(tint * a, a);
}`];
/** Dashes and gaps of an estimated trail lie still in the room, each 4 cm long. */
const DASHES = 1 / 0.08;

/** Red, green and blue of a colour such as #ff6500, from 0 to 1. */
export const rgb = hex => [1, 3, 5].map(i => parseInt(hex.slice(i, i + 2), 16) / 255);
const linear = hex => rgb(hex).map(v => v ** 2.2);

let able = false;
/** Whether this browser can draw at all. The context it takes to find out is given back at once. */
export function canDraw() {
  if (able) return true;
  const gl = document.createElement('canvas').getContext('webgl2');
  gl?.getExtension('WEBGL_lose_context')?.loseContext();
  return able = !!gl;
}

/**
 * Draws one figure. A graphics context costs memory and browsers allow only a few
 * of them, so it is taken by open and given back by close; gl is null in between.
 */
export class FigureRenderer {
  /** onChange is called when the picture was lost and when it came back. */
  constructor(onChange) {
    this.onChange = onChange;
    this.gl = null;
    /** True while the browser has taken the context away. */
    this.gone = false;
    this.lost = event => { event.preventDefault(); this.gone = true; this.onChange(); };
    this.back = () => { this.gone = false; this.build(); this.onChange(); };
  }
  /** Takes a canvas that never had a context; throws where there is none to be had. */
  open(canvas) {
    const gl = canvas.getContext('webgl2', { antialias: true, alpha: false, powerPreference: 'low-power', preserveDrawingBuffer: false });
    if (!gl) throw new Error('WebGL2 is not available');
    Object.assign(this, { canvas, gl, gone: false });
    this.build();
    // Phones take the graphics memory away when the page is in the background.
    canvas.addEventListener('webglcontextlost', this.lost);
    canvas.addEventListener('webglcontextrestored', this.back);
  }
  close() {
    if (!this.gl) return;
    this.canvas.removeEventListener('webglcontextlost', this.lost);
    this.canvas.removeEventListener('webglcontextrestored', this.back);
    this.gl.getExtension('WEBGL_lose_context')?.loseContext();
    this.gl = null;
  }

  build() {
    const gl = this.gl;
    this.programs = { body: this.program(BODY), shadow: this.program(SHADOW), floor: this.program(FLOOR), trail: this.program(TRAIL) };
    const mesh = bodyMesh();
    this.count = mesh.index.length;
    this.wide = mesh.index instanceof Uint32Array;
    this.figure = gl.createVertexArray();
    gl.bindVertexArray(this.figure);
    const attribute = (slot, data, size, type, normalised = false) => {
      gl.bindBuffer(gl.ARRAY_BUFFER, gl.createBuffer());
      gl.bufferData(gl.ARRAY_BUFFER, data, gl.STATIC_DRAW);
      gl.enableVertexAttribArray(slot);
      if (type === gl.UNSIGNED_BYTE && !normalised) gl.vertexAttribIPointer(slot, size, type, 0, 0);
      else gl.vertexAttribPointer(slot, size, type, normalised, 0, 0);
    };
    const trait = new Float32Array(mesh.side.length * 2);
    mesh.side.forEach((v, i) => { trait[i * 2] = v; trait[i * 2 + 1] = mesh.shade[i]; });
    attribute(0, mesh.position, 3, gl.FLOAT);
    attribute(1, mesh.normal, 3, gl.FLOAT);
    attribute(2, mesh.bones, 4, gl.UNSIGNED_BYTE);
    attribute(3, mesh.weights, 4, gl.UNSIGNED_BYTE, true);
    attribute(4, trait, 2, gl.FLOAT);
    gl.bindBuffer(gl.ELEMENT_ARRAY_BUFFER, gl.createBuffer());
    gl.bufferData(gl.ELEMENT_ARRAY_BUFFER, mesh.index, gl.STATIC_DRAW);
    this.ground = gl.createVertexArray();
    gl.bindVertexArray(this.ground);
    attribute(0, new Float32Array([-1, -1, 1, -1, -1, 1, 1, 1]), 2, gl.FLOAT);
    this.ribbon = gl.createVertexArray();
    gl.bindVertexArray(this.ribbon);
    this.ribbonData = gl.createBuffer();
    gl.bindBuffer(gl.ARRAY_BUFFER, this.ribbonData);
    [[0, 3, 0], [1, 3, 12], [2, 2, 24], [3, 2, 32]].forEach(([slot, size, offset]) => { gl.enableVertexAttribArray(slot); gl.vertexAttribPointer(slot, size, gl.FLOAT, false, 40, offset); });
    gl.bindVertexArray(null);
    this.shadowSize = 512;
    this.shadowMap = gl.createTexture();
    gl.bindTexture(gl.TEXTURE_2D, this.shadowMap);
    gl.texStorage2D(gl.TEXTURE_2D, 4, gl.RGBA8, this.shadowSize, this.shadowSize);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR_MIPMAP_LINEAR);
    for (const side of [gl.TEXTURE_WRAP_S, gl.TEXTURE_WRAP_T]) gl.texParameteri(gl.TEXTURE_2D, side, gl.CLAMP_TO_EDGE);
    const depth = gl.createRenderbuffer();
    gl.bindRenderbuffer(gl.RENDERBUFFER, depth);
    gl.renderbufferStorage(gl.RENDERBUFFER, gl.DEPTH_COMPONENT16, this.shadowSize, this.shadowSize);
    this.shadowFrame = gl.createFramebuffer();
    gl.bindFramebuffer(gl.FRAMEBUFFER, this.shadowFrame);
    gl.framebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, this.shadowMap, 0);
    gl.framebufferRenderbuffer(gl.FRAMEBUFFER, gl.DEPTH_ATTACHMENT, gl.RENDERBUFFER, depth);
    gl.bindFramebuffer(gl.FRAMEBUFFER, null);
  }

  program([vertex, fragment]) {
    const gl = this.gl, program = gl.createProgram();
    for (const [type, source] of [[gl.VERTEX_SHADER, vertex], [gl.FRAGMENT_SHADER, fragment]]) {
      const shader = gl.createShader(type);
      gl.shaderSource(shader, source);
      gl.compileShader(shader);
      if (!gl.getShaderParameter(shader, gl.COMPILE_STATUS) && !gl.isContextLost()) throw new Error(gl.getShaderInfoLog(shader));
      gl.attachShader(program, shader);
    }
    gl.linkProgram(program);
    if (!gl.getProgramParameter(program, gl.LINK_STATUS) && !gl.isContextLost()) throw new Error(gl.getProgramInfoLog(program));
    const names = {};
    for (let i = 0, n = gl.getProgramParameter(program, gl.ACTIVE_UNIFORMS) ?? 0; i < n; i++) {
      const { name } = gl.getActiveUniform(program, i);
      names[name.replace('[0]', '')] = gl.getUniformLocation(program, name);
    }
    return { program, names };
  }

  resize() {
    const ratio = Math.min(devicePixelRatio || 1, 2), w = Math.max(1, Math.round(this.canvas.clientWidth * ratio)), h = Math.max(1, Math.round(this.canvas.clientHeight * ratio));
    if (this.canvas.width !== w || this.canvas.height !== h) { this.canvas.width = w; this.canvas.height = h; }
    return w / h;
  }

  draw({ camera, ...figure }) {
    if (!this.gl || this.gl.isContextLost()) return;
    const view = camera.matrices(this.resize());
    this.stage(figure, view, [0, 0, this.canvas.width, this.canvas.height]);
  }
  /**
   * Draws a figure on its floor into one box of the canvas, seen with the matrices of a camera.
   * trails: [{ tint, points }] with the points of trailAt
   */
  stage({ pose, known, centre, trails = [], colours }, { matrix, eye }, box) {
    const gl = this.gl, area = [centre[0] - 0.25, centre[1] - 0.2, 2.1];
    gl.enable(gl.DEPTH_TEST);
    gl.disable(gl.BLEND);
    // shadow picture
    gl.bindFramebuffer(gl.FRAMEBUFFER, this.shadowFrame);
    gl.viewport(0, 0, this.shadowSize, this.shadowSize);
    gl.clearColor(0, 0, 0, 0);
    gl.clear(gl.COLOR_BUFFER_BIT | gl.DEPTH_BUFFER_BIT);
    let { program, names } = this.programs.shadow;
    gl.useProgram(program);
    gl.uniform4fv(names.pose, pose);
    gl.uniform1fv(names.known, known);
    gl.uniform3fv(names.area, area);
    this.drawSurface();
    gl.bindFramebuffer(gl.FRAMEBUFFER, null);
    gl.activeTexture(gl.TEXTURE0);
    gl.bindTexture(gl.TEXTURE_2D, this.shadowMap);
    gl.generateMipmap(gl.TEXTURE_2D);
    // screen
    gl.viewport(...box);
    const back = [16 / 255, 16 / 255, 16 / 255];
    gl.clearColor(...back, 1);
    gl.clear(gl.COLOR_BUFFER_BIT | gl.DEPTH_BUFFER_BIT);
    ({ program, names } = this.programs.floor);
    gl.useProgram(program);
    gl.uniformMatrix4fv(names.view, false, matrix);
    gl.uniform3fv(names.area, area);
    gl.uniform3fv(names.back, back);
    gl.uniform1i(names.shadow, 0);
    gl.bindVertexArray(this.ground);
    gl.drawArrays(gl.TRIANGLE_STRIP, 0, 4);
    ({ program, names } = this.programs.body);
    gl.useProgram(program);
    gl.uniformMatrix4fv(names.view, false, matrix);
    gl.uniform4fv(names.pose, pose);
    gl.uniform1fv(names.known, known);
    gl.uniform3fv(names.eye, eye);
    gl.uniform3fv(names.left, linear(colours.left));
    gl.uniform3fv(names.right, linear(colours.right));
    gl.uniform3fv(names.base, linear(colours.base));
    this.drawSurface();
    if (trails.length) this.drawTrails(trails, matrix, box);
    gl.bindVertexArray(null);
  }

  drawSurface() {
    const { gl } = this;
    gl.bindVertexArray(this.figure);
    gl.drawElements(gl.TRIANGLES, this.count, this.wide ? gl.UNSIGNED_INT : gl.UNSIGNED_SHORT, 0);
  }
  drawTrails(trails, matrix, [, , width, height]) {
    const gl = this.gl, { program, names } = this.programs.trail;
    gl.useProgram(program);
    gl.uniformMatrix4fv(names.view, false, matrix);
    gl.uniform2f(names.screen, width / 2, height / 2);
    gl.uniform1f(names.wide, 2.4 * Math.min(devicePixelRatio || 1, 2));
    gl.enable(gl.BLEND);
    gl.blendFunc(gl.ONE, gl.ONE_MINUS_SRC_ALPHA);
    gl.depthMask(false);
    gl.bindVertexArray(this.ribbon);
    gl.bindBuffer(gl.ARRAY_BUFFER, this.ribbonData);
    for (const { tint, points } of trails) {
      const rows = [], n = points.length;
      for (let i = 1; i < n; i++) {
        const a = points[i - 1], b = points[i];
        if (!a || !b) continue;
        const dashes = a[4] && b[4] ? 0 : DASHES;
        for (const [x, y] of [[0, -1], [0, 1], [1, -1], [1, -1], [0, 1], [1, 1]]) rows.push(a[0], a[1], a[2], b[0], b[1], b[2], x, y, 1 - (i - 1 + x) / (n - 1), (x ? b : a)[3] * dashes);
      }
      if (!rows.length) continue;
      gl.uniform3fv(names.tint, rgb(tint));
      gl.bufferData(gl.ARRAY_BUFFER, new Float32Array(rows), gl.DYNAMIC_DRAW);
      gl.drawArrays(gl.TRIANGLES, 0, rows.length / 10);
    }
    gl.depthMask(true);
    gl.disable(gl.BLEND);
  }
}
