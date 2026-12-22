import { BONES } from './motion-body.js';
import { COMMON, FigureRenderer, SKIN } from './motion-gl.js';

/**
 * The second figure over the first one: translucent with a clear outline, in one colour.
 *
 * Two bodies that nearly coincide would cover each other in patches. So the ghost stands
 * a little behind its place when it is decided what hides what, and both surfaces come
 * from the same mesh, which tells for every point how far apart the two figures are. The
 * ghost is faint where they agree and clear where they do not: what can be seen of it is
 * the difference.
 */
const GHOST = [`${COMMON}${SKIN}
uniform vec4 other[${BONES.length * 3}];
uniform float seen[${BONES.length}];
uniform mat4 view; uniform vec3 eye; uniform float swell;
out vec3 place; out vec3 facing; out float support; out float apart;
void main() {
  skin(place, facing, support);
  vec4 a = vec4(0.0), b = vec4(0.0), c = vec4(0.0);
  float there = 0.0;
  for (int i = 0; i < 4; i++) {
    int k = int(bones[i]);
    a += other[k * 3] * weights[i]; b += other[k * 3 + 1] * weights[i]; c += other[k * 3 + 2] * weights[i];
    there += seen[k] * weights[i];
  }
  vec4 q = vec4(position, 1.0);
  apart = there < 0.25 ? 1.0 : smoothstep(0.025, 0.075, distance(place, vec3(dot(a, q), dot(b, q), dot(c, q))));
  float far = distance(eye, place);
  place += facing * swell * far;
  gl_Position = view * vec4(place, 1.0);
  // Never so far back that a foot would sink into the floor.
  vec4 behind = view * vec4(place + (place - eye) / far * min(0.05, max(place.z, 0.0) * 0.5), 1.0);
  gl_Position.z = behind.z / behind.w * gl_Position.w;
}`, `${COMMON}
in vec3 place; in vec3 facing; in float support; in float apart;
uniform vec3 eye; uniform vec3 tint; uniform float swell;
out vec4 color;
void main() {
  if (support < 0.25 || support < 0.75 && mod(gl_FragCoord.x + gl_FragCoord.y, 9.0) < 5.0) discard;
  vec3 n = normalize(facing);
  float rim = 1.0 - abs(dot(n, normalize(eye - place)));
  float a = (swell > 0.0 ? 1.0 : 0.45 + 0.35 * rim * rim) * mix(0.10, 1.0, apart);
  color = vec4(tint * (swell > 0.0 ? 1.0 : 0.75 + 0.25 * n.z) * a, a);
}`];

/** Draws two figures: in one room, the second as a ghost, or in two rooms side by side. */
export class PairRenderer extends FigureRenderer {
  build() {
    super.build();
    this.programs.ghost = this.program(GHOST);
  }
  /** first and second are figures as in FigureRenderer.stage; besides is the view of the second one's own room, if it has one. */
  draw({ camera, first, second, tint, turnedView }) {
    const { gl } = this;
    if (!gl || gl.isContextLost()) return;
    const aspect = this.resize(), { width, height } = this.canvas, half = width >> 1;
    if (!turnedView) {
      const view = camera.matrices(aspect);
      this.stage(first, view, [0, 0, width, height]);
      this.ghost(second, first, view, tint, 4 * Math.tan(camera.fov / 2) * Math.min(devicePixelRatio || 1, 2) / height);
      return;
    }
    gl.enable(gl.SCISSOR_TEST);
    for (const [figure, view, box] of [[second, turnedView(half / height), [0, 0, half, height]], [first, camera.matrices(half / height), [width - half, 0, half, height]]]) {
      gl.scissor(...box);
      this.stage(figure, view, box);
    }
    gl.disable(gl.SCISSOR_TEST);
  }
  ghost({ pose, known }, other, { matrix, eye }, tint, outline) {
    const { gl } = this, { program, names } = this.programs.ghost, figure = () => gl.drawElements(gl.TRIANGLES, this.count, this.wide ? gl.UNSIGNED_INT : gl.UNSIGNED_SHORT, 0);
    gl.useProgram(program);
    gl.uniformMatrix4fv(names.view, false, matrix);
    gl.uniform3fv(names.eye, eye);
    gl.uniform4fv(names.pose, pose);
    gl.uniform1fv(names.known, known);
    gl.uniform4fv(names.other, other.pose);
    gl.uniform1fv(names.seen, other.known);
    const colour = [1, 3, 5].map(i => parseInt(tint.slice(i, i + 2), 16) / 255);
    gl.uniform3fv(names.tint, colour);
    gl.uniform1f(names.swell, 0);
    gl.bindVertexArray(this.figure);
    // First only how far away it is, so that no part shines through another one.
    gl.colorMask(false, false, false, false);
    figure();
    gl.colorMask(true, true, true, true);
    gl.enable(gl.BLEND);
    gl.blendFunc(gl.ONE, gl.ONE_MINUS_SRC_ALPHA);
    gl.depthMask(false);
    gl.depthFunc(gl.LEQUAL);
    figure();
    // The far side of a slightly larger figure looks out all around: an outline two pixels wide. A dark one
    // around it can be seen where the ghost stands before the other figure, which is as bright as the outline.
    gl.enable(gl.CULL_FACE);
    gl.cullFace(gl.FRONT);
    for (const [width, shade] of [[outline * 2, [0.06, 0.06, 0.06]], [outline, colour]]) {
      gl.uniform1f(names.swell, width);
      gl.uniform3fv(names.tint, shade);
      figure();
    }
    gl.disable(gl.CULL_FACE);
    gl.depthFunc(gl.LESS);
    gl.depthMask(true);
    gl.disable(gl.BLEND);
    gl.bindVertexArray(null);
  }
}
