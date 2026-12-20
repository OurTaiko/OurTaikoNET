import {
  BackSide,
  BufferAttribute,
  BufferGeometry,
  Camera,
  ClampToEdgeWrapping,
  CustomBlending,
  DataTexture,
  DoubleSide,
  DynamicDrawUsage,
  FrontSide,
  LinearFilter,
  LinearMipmapLinearFilter,
  Matrix4,
  Mesh,
  NoColorSpace,
  OneFactor,
  OneMinusSrcAlphaFactor,
  PlaneGeometry,
  RepeatWrapping,
  RGBAFormat,
  Scene,
  SRGBColorSpace,
  ShaderMaterial,
  SrcAlphaFactor,
  Texture,
  UnsignedByteType,
  Vector2,
  Vector4,
  WebGLRenderer,
  WebGLRenderTarget,
} from 'three'
import {
  loadBase,
  loadPaint,
  loadPart,
  loadPuchi,
  partImage,
  partPixels,
  type DonBase,
} from './assets'
import {
  catalogUrl,
  donSource,
  resolveDonLook,
  type DonCatalog,
  type DonLook,
  type DonRoot,
} from './catalog'
import {
  baseAnim,
  DonAnim,
  DonAnimator,
  type DonMotionName,
  donMotionNames,
  donRestBpm,
  mirrorOffset,
  modelMatrix,
  parseHexColor,
  recolorPixels,
  scale720,
} from './chara'
import { motionFrameRate } from './motions'
import { drawStage, type DonPartData } from './part'
import { otanimClipFor, otanimMesh, OtanimPlayer, type Otanim } from './otanim'
import {
  compositeFragment,
  modelFragment,
  modelVertex,
  outlineFragment,
  outlineVertex,
  puchiAnimFragment,
  puchiAnimVertex,
  puchiFragment,
  puchiVertex,
  screenVertex,
} from './shaders'

// The area a Don is laid out in, in YataiDON's 1080-line units (its 720-line skin times 1.5): it is
// fitted into the canvas (centred), and the Don's feet are at (pivotX, pivotY) of it, measured from
// its bottom left. The defaults are the game's DonPreview pictures: 480 × 560 with the feet at
// (0.5, 0.15), room for the tallest costumes and a puchichara.
export type DonFrame = {
  width: number
  height: number
  pivotX: number
  pivotY: number
  drawScale: number
}
export const defaultDonFrame: DonFrame = {
  width: 480,
  height: 560,
  pivotX: 0.5,
  pivotY: 0.15,
  drawScale: 1,
}

export type DonRendererState = { loading: boolean; error: Error | null }

export type DonRendererOptions = {
  catalog: DonCatalog
  // Where the catalog's files are read from (catalog.ts DonRoot).
  root: DonRoot
  bpm?: number
  frame?: Partial<DonFrame>
  // Keeps the canvas's picture readable after it is shown (toBlob / toDataURL), at some cost.
  preserveDrawingBuffer?: boolean
  onStateChange?: (state: DonRendererState) => void
  // The renderer does not run by itself: it has no animation loop and never reads the page's
  // clock. It is drawn when `draw` is called, at the time `draw` is given, and that time is all
  // the time it knows (a chart player's: it stops, jumps and runs at any speed, and the Don with
  // it). The times of setMotion and setMirrored are then on that clock too.
  externalClock?: boolean
  // A one-shot motion (Combo, FullCombo, Miss…) plays over and over instead of going back to the
  // loop it interrupted: a preview showing one state at a time.
  repeatMotion?: boolean
}

export type DonRenderer = {
  // Dresses the Don; the previous look stays until the new one has loaded. Resolves when it shows,
  // a later look replaced it, or it failed (state.error).
  setLook(look: DonLook): Promise<void>
  // Starts a motion; a one-shot returns to the loop it interrupted. `at`: when, on the clock
  // `draw` is given (externalClock; left out, the time it was last given).
  setMotion(name: DonMotionName, at?: number): void
  setMirrored(mirrored: boolean, at?: number): void
  // Beats a minute (of the clock `draw` is given, with externalClock).
  setBpm(bpm: number): void
  // With externalClock: brings the motion, the face and the puchichara to `at` (milliseconds on
  // the caller's clock, which may stop or go back) and `beat` (the chart's beat then: a looping
  // motion follows it; left out, motions are stepped by the clock alone), and draws the canvas if
  // that changed the picture. True if it drew. Without externalClock the renderer draws itself.
  draw(at: number, beat?: number): boolean
  // With externalClock: the clock was set somewhere else (a seek). The next `draw` puts a looping
  // motion at its place in the beat it is given, whichever way the clock went.
  jumped(): void
  // The canvas it draws on (the one it was made with).
  readonly canvas: HTMLCanvasElement
  // The motion running now, by the name it is asked for by (the same whichever way the Don
  // faces); null before the motions have loaded.
  readonly running: DonMotionName | null
  // Whether this Don has a motion of that name: a chart player asks for motions by name, and
  // leaves the Don as it is for one that is not there.
  has(name: string): name is DonMotionName
  // Holds the motion at a point of its loop (0..1), or lets it run again (null).
  freeze(progress: number | null): void
  // The size the canvas is shown at in CSS pixels (smaller than its layout box when it is scaled
  // down) and the device pixel ratio.
  resize(width: number, height: number, pixelRatio: number): void
  readonly state: DonRendererState
  // Frees everything, the canvas's WebGL context too: a new renderer needs a new canvas.
  dispose(): void
}

const layoutScale = 1.5 // 1080 lines over YataiDON's 720
// YataiDON draws into a target at twice its screen. That is twice the CSS pixels here: a screen of
// pixel ratio 2 or more already has them, and a larger target only costs fill.
const supersample = 2
const msaa = 4
// The motions are keyframed at 60 a second and the puchichara's bob is smooth at that rate: a
// faster screen gets a frame drawn every other refresh. A tick this early after the last drawing
// waits (three quarters of the interval, so that a 60 Hz screen's uneven refreshes all draw).
// Exported for whoever calls `draw` itself (externalClock).
export const minFrameMs = (0.75 * 1000) / motionFrameRate
const puchiFrameMs = 850
// Puchichara and makeup textures kept by a renderer: the one worn and the last few tried on (a
// dressing room goes through hundreds).
const keptPictures = 4
// YataiDON PAINT_PLANE_SCALE: makeup is drawn on a face plate a third larger than the plain face's.
export const paintPlaneScale = 4 / 3

// One part's GPU objects in this renderer: geometry per primitive (skinned on the CPU) and the
// textures of its pictures, recoloured ones by colours.
type PartGpu = {
  data: DonPartData
  geometries: BufferGeometry[]
  textures: (Texture | null)[]
  recolored: Map<string, (Texture | null)[]>
  jointMap: Int32Array
  skin: Float32Array
  // the bind positions skinning starts from: the part's own, but for the face plates while the
  // Don wears makeup (scaled by faceScale about each plate's centre)
  sources: Float32Array[]
  faceScale: number
  lastUsed: number
}

// A dressed Don: its parts, the scene that draws them in YataiDON's order, the face materials.
type Outfit = {
  parts: PartGpu[]
  scene: Scene
  materials: ShaderMaterial[]
  faceRects: Vector4[]
  // faces in the sheet the face plates show (the base one's or the makeup's)
  faceCount: number
  puchi: Texture | null
  // the puchichara's animation when it is an .otanim (puchi is then its texture)
  puchiAnim: Otanim | null
  key: string
}

export function createDonRenderer(
  canvas: HTMLCanvasElement,
  options: DonRendererOptions,
): DonRenderer {
  const { catalog, root } = options
  const frame: DonFrame = { ...defaultDonFrame, ...options.frame }
  const renderer = new WebGLRenderer({
    canvas,
    alpha: true,
    premultipliedAlpha: true,
    antialias: false,
    preserveDrawingBuffer: options.preserveDrawingBuffer ?? false,
  })
  renderer.setPixelRatio(1)
  renderer.autoClear = false
  renderer.sortObjects = false
  renderer.setClearColor(0x000000, 0)

  // Unity's "Forced On" anisotropic filtering (the Ultra quality level): at least 9
  const anisotropy = Math.min(9, renderer.capabilities.getMaxAnisotropy())

  const white = new DataTexture(new Uint8Array([255, 255, 255, 255]), 1, 1)
  white.needsUpdate = true

  // shared by every outline material
  const outlineUniform = { value: new Vector2(0, 0.3) }
  const screenSizeUniform = { value: new Vector2(1, 1) }

  const camera = new Camera()
  camera.matrixAutoUpdate = false
  const screenCamera = new Camera()
  const quad = new PlaneGeometry(2, 2)
  const compositeMaterial = new ShaderMaterial({
    uniforms: { map: { value: null }, texel: { value: new Vector2() }, thickness: { value: 3 } },
    vertexShader: screenVertex,
    fragmentShader: compositeFragment,
    depthTest: false,
    depthWrite: false,
    ...premultipliedBlending(),
  })
  const compositeScene = new Scene().add(noCull(new Mesh(quad, compositeMaterial)))
  const puchiMaterial = new ShaderMaterial({
    uniforms: {
      map: { value: null },
      rect: { value: new Vector4() },
      frame: { value: 0 },
      mirrored: { value: 0 },
    },
    vertexShader: puchiVertex,
    fragmentShader: puchiFragment,
    depthTest: false,
    depthWrite: false,
    ...premultipliedBlending(),
  })
  const puchiScene = new Scene().add(noCull(new Mesh(quad, puchiMaterial)))
  // An animated puchichara: its triangles rebuilt each frame, in clip space.
  const puchiAnimGeometry = new BufferGeometry()
  const puchiAnimMaterial = new ShaderMaterial({
    uniforms: { map: { value: null }, premultiplied: { value: 0 } },
    vertexShader: puchiAnimVertex,
    fragmentShader: puchiAnimFragment,
    // mirrored, its triangles turn the other way
    side: DoubleSide,
    depthTest: false,
    depthWrite: false,
    ...premultipliedBlending(),
  })
  const puchiAnimMesh = noCull(new Mesh(puchiAnimGeometry, puchiAnimMaterial))
  puchiAnimMesh.frustumCulled = false
  const puchiAnimScene = new Scene().add(puchiAnimMesh)
  let puchiPlayer: OtanimPlayer | null = null
  // the motion asked for is a one-shot (and repeatMotion plays it again when it ends)
  let motionIsOneShot = false

  let target: WebGLRenderTarget | null = null
  let cssWidth = 0
  let cssHeight = 0
  let pixelRatio = 1
  let width = 0 // canvas pixels
  let height = 0

  let base: DonBase | null = null
  let faceTexture: Texture | null = null
  let animator: DonAnimator | null = null
  let outfit: Outfit | null = null
  const gpuParts = new Map<DonPartData, PartGpu>()
  const puchiTextures = new Map<string, Texture>()
  const paintTextures = new Map<string, { texture: Texture; count: number }>()
  let clock = 0

  let bpm = options.bpm ?? donRestBpm
  let mirrored = false
  let motion: DonMotionName = 'Normal'
  let frozenAt: number | null = null

  let dirty = true
  let posed = { anim: -1, frame: -1, outfit: null as Outfit | null }
  let shownFace = -1
  let raf = 0
  let drawnAt = -Infinity // the latest tick that went on to draw
  // the clock's time the canvas was last composited at (a puchichara moves with it)
  let compositedAt = NaN
  let disposed = false
  let lookToken = 0
  let pending = 0
  let failure: Error | null = null // the latest look's
  let state: DonRendererState = { loading: false, error: null }
  const setState = (next: DonRendererState) => {
    if (next.loading === state.loading && next.error === state.error) return
    state = next
    options.onStateChange?.(state)
  }

  const external = options.externalClock === true
  // The caller's clock as it was last given (externalClock).
  let time = 0
  const now = () => (external ? time : performance.now())

  // ---- loading ----

  async function ensureBase(): Promise<DonBase> {
    if (base) return base
    const loaded = await loadBase(catalog, root)
    if (disposed || base) return base ?? loaded
    base = loaded
    faceTexture = faceSheetTexture(loaded.faceSheet)
    const t = now()
    animator = new DonAnimator(loaded.motions, loaded.faceTimelines, loaded.faceCount, t)
    animator.bpm = bpm
    animator.setMirror(mirrored, t)
    animator.setAnim(DonAnim[motion], t)
    motionIsOneShot = !animator.isLooping
    applyFrozen()
    dirty = true
    return loaded
  }

  function partGpu(
    data: DonPartData,
    bitmaps: (ImageBitmap | null)[],
    motions: DonBase['motions'],
  ): PartGpu {
    let gpu = gpuParts.get(data)
    if (!gpu) {
      const geometries = data.primitives.map((prim) => {
        const geometry = new BufferGeometry()
        geometry.setAttribute(
          'position',
          new BufferAttribute(new Float32Array(prim.positions), 3).setUsage(DynamicDrawUsage),
        )
        geometry.setAttribute(
          'normal',
          new BufferAttribute(new Float32Array(prim.normals), 3).setUsage(DynamicDrawUsage),
        )
        geometry.setAttribute('uv', new BufferAttribute(prim.uv, 2))
        geometry.setAttribute('thickness', new BufferAttribute(prim.thickness, 1))
        geometry.setIndex(new BufferAttribute(prim.indices, 1))
        return geometry
      })
      const textures = bitmaps.map((bitmap) => (bitmap ? imageTexture(bitmap, anisotropy) : null))
      const joints = data.jointNames.length
      const jointMap = new Int32Array(joints)
      data.jointNames.forEach((name, j) => (jointMap[j] = motions.joints.get(name) ?? -1))
      gpu = {
        data,
        geometries,
        textures,
        recolored: new Map(),
        jointMap,
        skin: new Float32Array(joints * 16),
        sources: data.primitives.map((prim) => prim.positions),
        faceScale: 1,
        lastUsed: 0,
      }
      gpuParts.set(data, gpu)
    }
    gpu.lastUsed = ++clock
    return gpu
  }

  // The part's pictures with the recolourable ones recoloured (YataiDON recolor_texture).
  async function recolored(
    gpu: PartGpu,
    colors: [string, string, string],
  ): Promise<(Texture | null)[]> {
    const key = colors.join(',').toUpperCase()
    const cached = gpu.recolored.get(key)
    if (cached) {
      // the most recently used last
      gpu.recolored.delete(key)
      gpu.recolored.set(key, cached)
      return cached
    }
    const [body, face, rim] = colors.map(parseHexColor)
    const result = gpu.textures.slice()
    const images = new Set(
      gpu.data.materials.filter((m) => m.recolor && m.image >= 0).map((m) => m.image),
    )
    for (const index of images) {
      const image = gpu.data.images[index]
      if (!image) continue
      const source = await partPixels(image)
      const bytes = new Uint8Array(source.data)
      recolorPixels(bytes, body, face, rim)
      const texture = new DataTexture(
        bytes,
        source.width,
        source.height,
        RGBAFormat,
        UnsignedByteType,
      )
      setPictureSampling(texture, anisotropy)
      texture.needsUpdate = true
      result[index] = texture
    }
    // two colour sets a part (a page switching between 1P's and 2P's)
    if (gpu.recolored.size >= 2) {
      const [oldest, textures] = gpu.recolored.entries().next().value as [
        string,
        (Texture | null)[],
      ]
      textures.forEach((t, i) => t !== gpu.textures[i] && t?.dispose())
      gpu.recolored.delete(oldest)
    }
    gpu.recolored.set(key, result)
    return result
  }

  async function setLook(look: DonLook): Promise<void> {
    const token = ++lookToken
    pending++
    failure = null
    setState({ loading: true, error: null })
    try {
      const resolved = resolveDonLook(catalog, look)
      const [loadedBase, datas, puchiFile, paintBitmap] = await Promise.all([
        ensureBase(),
        Promise.all(
          resolved.parts.map((p) => loadPart(donSource(root, p.item.file), p.normalizeFace)),
        ),
        resolved.puchi ? loadPuchi(donSource(root, resolved.puchi.file)) : Promise.resolve(null),
        resolved.paint ? loadPaint(donSource(root, resolved.paint.file)) : Promise.resolve(null),
      ])
      const bitmaps = await Promise.all(
        datas.map((data) =>
          Promise.all(data.images.map((image) => (image ? partImage(image) : null))),
        ),
      )
      if (disposed || token !== lookToken) return
      const gpus = datas.map((data, i) => partGpu(data, bitmaps[i], loadedBase.motions))
      const textures = await Promise.all(gpus.map((gpu) => recolored(gpu, resolved.colors)))
      if (disposed || token !== lookToken) return
      let puchi: Texture | null = null
      if (resolved.puchi && puchiFile) {
        // textures are kept by the canonical address, as the files are (assets.ts)
        const url = catalogUrl(root, resolved.puchi.file)
        puchi = takeNewest(puchiTextures, url) ?? null
        if (!puchi) {
          // drawn straight onto the canvas: no colour space
          puchi = imageTexture(puchiFile.bitmap, 1)
          puchi.colorSpace = NoColorSpace
          puchi.wrapS = puchi.wrapT = ClampToEdgeWrapping
          puchiTextures.set(url, puchi)
        }
      }
      // the makeup's sheet in place of the plain face (YataiDON Chara3D::set_paint)
      let face = { texture: faceTexture, count: loadedBase.faceCount }
      if (resolved.paint && paintBitmap) {
        const url = catalogUrl(root, resolved.paint.file)
        let sheet = takeNewest(paintTextures, url)
        if (!sheet) {
          sheet = {
            texture: faceSheetTexture(paintBitmap),
            count: paintBitmap.width > 0 ? Math.floor(paintBitmap.height / paintBitmap.width) : 0,
          }
          paintTextures.set(url, sheet)
        }
        face = sheet
      }
      const faceScale = resolved.paint ? paintPlaneScale : 1
      for (const gpu of gpus) scaleFacePlates(gpu, faceScale)
      const key =
        JSON.stringify(resolved.parts.map((p) => [p.kind, p.item.id])) +
        resolved.colors +
        (resolved.paint?.id ?? 0)
      dress(gpus, textures, puchi, puchiFile?.anim ?? null, face, key)
      trimParts()
      // the ones worn are the newest: what goes is what was tried on before
      trimOldest(puchiTextures, keptPictures, (t) => t.dispose())
      trimOldest(paintTextures, keptPictures, (s) => s.texture.dispose())
    } catch (error) {
      if (token === lookToken) failure = error instanceof Error ? error : new Error(String(error))
    } finally {
      pending--
      if (!disposed) setState({ loading: pending > 0, error: failure })
    }
  }

  function dress(
    parts: PartGpu[],
    textures: (Texture | null)[][],
    puchi: Texture | null,
    puchiAnim: Otanim | null,
    face: { texture: Texture | null; count: number },
    key: string,
  ) {
    const old = outfit
    const scene = new Scene()
    const materials: ShaderMaterial[] = []
    const faceRects: Vector4[] = []
    const meshes: Mesh[] = []
    const outlines: Mesh[] = []
    parts.forEach((part, p) => {
      const data = part.data
      const main = data.materials.map((info, m) => {
        const uvRect = new Vector4(1, 1, 0, 0)
        if (info.face) faceRects.push(uvRect)
        const map = info.face ? face.texture : info.image >= 0 ? textures[p][info.image] : null
        const material = new ShaderMaterial({
          uniforms: {
            map: { value: map ?? white },
            // a Unity colour property in a linear project: gamma-space numbers made linear
            color: {
              value: new Vector4(
                srgbToLinear(info.color[0]),
                srgbToLinear(info.color[1]),
                srgbToLinear(info.color[2]),
                info.color[3],
              ),
            },
            uvRect: { value: uvRect },
            alphaClip: { value: info.face ? 0 : 1 },
          },
          vertexShader: modelVertex,
          fragmentShader: modelFragment,
          side: info.twoSided ? DoubleSide : FrontSide,
          ...modelBlending(),
        })
        material.name = info.name || 'material ' + m
        materials.push(material)
        return material
      })
      const outline = data.materials.map((info, m) => {
        const material = new ShaderMaterial({
          uniforms: {
            map: { value: main[m].uniforms.map.value },
            uvRect: main[m].uniforms.uvRect,
            outline: outlineUniform,
            screenSize: screenSizeUniform,
          },
          vertexShader: outlineVertex,
          fragmentShader: outlineFragment,
          side: BackSide,
          ...modelBlending(),
        })
        material.name = (info.name || 'material ' + m) + ' outline'
        materials.push(material)
        return material
      })
      // 1. opaque and alpha-tested meshes 2. the face plane 3. alpha-blended sheets
      for (let stage = 0; stage < 3; stage++)
        data.primitives.forEach((prim, i) => {
          const info = data.materials[prim.material]
          if (info && drawStage(info) === stage)
            meshes.push(fixed(new Mesh(part.geometries[i], main[prim.material])))
        })
      // the black line: back faces pushed out along their normals, under the model
      data.primitives.forEach((prim, i) => {
        const info = data.materials[prim.material]
        if (info && !info.face)
          outlines.push(fixed(new Mesh(part.geometries[i], outline[prim.material])))
      })
    })
    // each part's meshes, then every part's outline hull
    scene.add(...meshes, ...outlines)
    outfit = { parts, scene, materials, faceRects, faceCount: face.count, puchi, puchiAnim, key }
    if (puchiPlayer?.file !== puchiAnim)
      puchiPlayer = puchiAnim ? new OtanimPlayer(puchiAnim) : null
    posed = { anim: -1, frame: -1, outfit: null }
    shownFace = -1
    dirty = true
    if (old) old.materials.forEach((m) => m.dispose())
  }

  // Frees the GPU objects of parts nobody wears beyond the last eight.
  function trimParts() {
    const wearing = new Set(outfit?.parts)
    const idle = [...gpuParts.values()]
      .filter((g) => !wearing.has(g))
      .sort((a, b) => a.lastUsed - b.lastUsed)
    for (const gpu of idle.slice(0, Math.max(0, idle.length - 8))) {
      disposePart(gpu)
      gpuParts.delete(gpu.data)
    }
  }

  function disposePart(gpu: PartGpu) {
    gpu.geometries.forEach((g) => g.dispose())
    gpu.textures.forEach((t) => t?.dispose())
    for (const textures of gpu.recolored.values())
      textures.forEach((t, i) => t !== gpu.textures[i] && t?.dispose())
  }

  // ---- motion ----

  function applyFrozen() {
    if (!animator) return
    if (frozenAt === null) animator.setFrozen(false)
    else {
      animator.setFrozen(true)
      animator.setAnimProgress(frozenAt)
    }
  }

  // CPU skinning: each joint's pose times the part's inverse bind matrix, blended by weight.
  function pose(motions: DonBase['motions'], anim: number, frameIndex: number) {
    if (!outfit) return
    const poses = motions.posesOf(anim)
    const joints = motions.jointCount
    const m = new Matrix4()
    const ib = new Matrix4()
    for (const part of outfit.parts) {
      const data = part.data
      for (let j = 0; j < part.jointMap.length; j++) {
        const k = part.jointMap[j]
        // bones the motions do not have stay at the part's bind pose
        if (k < 0) m.identity()
        else {
          m.fromArray(poses, (frameIndex * joints + k) * 16)
          m.multiply(ib.fromArray(data.inverseBind, j * 16))
        }
        part.skin.set(m.elements, j * 16)
      }
      skinPart(part)
    }
  }

  // ---- drawing ----

  function layout() {
    const ppu = Math.min(width / frame.width, height / frame.height) // canvas pixels a layout unit
    const ox = (width - frame.width * ppu) / 2
    const oy = (height - frame.height * ppu) / 2
    return {
      ppu,
      x: ox + frame.pivotX * frame.width * ppu,
      y: oy + (1 - frame.pivotY) * frame.height * ppu,
    }
  }

  function ensureTarget(): number {
    const max = Math.min(4096, renderer.capabilities.maxTextureSize)
    const ss = Math.min(Math.max(1, supersample / pixelRatio), max / Math.max(width, height))
    const w = Math.max(16, Math.round(width * ss))
    const h = Math.max(16, Math.round(height * ss))
    if (!target || target.width !== w || target.height !== h) {
      target?.dispose()
      target = new WebGLRenderTarget(w, h, {
        samples: Math.min(msaa, renderer.capabilities.maxSamples),
        depthBuffer: true,
        generateMipmaps: false,
        minFilter: LinearFilter,
        magFilter: LinearFilter,
        // as the game's linear-space target: sRGB storage, blending in linear
        colorSpace: SRGBColorSpace,
      })
      dirty = true
    }
    return w / width
  }

  function render3d(ss: number) {
    if (!target || !outfit) return
    const { ppu, x, y } = layout()
    const tw = target.width
    const th = target.height
    // Drawn in layout units, as the game does (its depth range is in those units too), over the
    // whole target.
    const ppuTarget = ppu * ss
    const cx = tw / ppuTarget / 2
    const cy = th / ppuTarget / 2
    // YataiDON's camera: orthographic, from z = -100 looking at +z, up -y (a y-down 2D area).
    const view = new Matrix4().set(1, 0, 0, -cx, 0, -1, 0, cy, 0, 0, -1, -100, 0, 0, 0, 1)
    camera.matrix.copy(view).invert()
    camera.matrixWorldNeedsUpdate = true
    const near = 0.01
    const far = 1000
    // prettier-ignore
    camera.projectionMatrix.set(
      1 / cx, 0, 0, 0,
      0, 1 / cy, 0, 0,
      0, 0, -2 / (far - near), -(far + near) / (far - near),
      0, 0, 0, 1,
    )
    camera.projectionMatrixInverse.copy(camera.projectionMatrix).invert()
    const size = scale720 * layoutScale * frame.drawScale
    const model = modelMatrix(x / ppu, y / ppu, size, mirrored)
    for (const child of outfit.scene.children) {
      child.matrix.copy(model)
      child.matrixWorldNeedsUpdate = true
    }
    outlineUniform.value.x = (2.5 * frame.drawScale * (1080 * ppuTarget)) / 720
    screenSizeUniform.value.set(tw, th)
    renderer.setRenderTarget(target)
    renderer.clear(true, true, true)
    renderer.render(outfit.scene, camera)
    renderer.setRenderTarget(null)
  }

  function composite(ss: number, t: number) {
    if (!target) return
    const { ppu, x, y } = layout()
    renderer.setRenderTarget(null)
    renderer.clear(true, true, true)
    if (outfit) {
      compositeMaterial.uniforms.map.value = target.texture
      compositeMaterial.uniforms.texel.value.set(1 / target.width, 1 / target.height)
      // YataiDON's 3 texels of a target at twice the screen: 1.5 screen pixels at 1080 lines
      compositeMaterial.uniforms.thickness.value = 1.5 * frame.drawScale * ppu * ss
      renderer.render(compositeScene, screenCamera)
    }
    const puchi = outfit?.puchi
    if (puchi && outfit?.puchiAnim) drawPuchiAnim(outfit.puchiAnim, puchi, t, x, y, ppu)
    else if (puchi) {
      // YataiDON Chara3D::draw_puchi: 150 px square, 90 px to the Don's back side and 120 up, two
      // frames 850 ms each, bobbing 6 px over two frames.
      const s = layoutScale * frame.drawScale * ppu
      // (a chart player's clock may be before its zero)
      const frameIndex = Math.floor(t / puchiFrameMs) & 1
      const bob = Math.sin((t / (puchiFrameMs * 2)) * 2 * Math.PI) * 6 * s
      const half = (150 * s) / 2
      const px = x + (mirrored ? 90 : -90) * s
      const py = y - (120 * s - bob)
      const toClipX = (v: number) => (v / width) * 2 - 1
      const toClipY = (v: number) => 1 - (v / height) * 2
      puchiMaterial.uniforms.map.value = puchi
      puchiMaterial.uniforms.rect.value.set(
        toClipX(px - half),
        toClipY(py + half),
        toClipX(px + half),
        toClipY(py - half),
      )
      puchiMaterial.uniforms.frame.value = frameIndex
      puchiMaterial.uniforms.mirrored.value = mirrored ? 1 : 0
      renderer.render(puchiScene, screenCamera)
    }
  }

  // An animated puchichara: the same 150 px square as the two-frame one (without its bob: it moves
  // by itself), playing the clip the Don's motion asks for at the Don's tempo (the game's
  // PuchiAnimGraphic).
  function drawPuchiAnim(
    anim: Otanim,
    texture: Texture,
    t: number,
    x: number,
    y: number,
    ppu: number,
  ) {
    const name = donMotionNames[(animator?.animIndex ?? DonAnim.Normal) % mirrorOffset]
    if (puchiPlayer?.file !== anim) puchiPlayer = new OtanimPlayer(anim)
    const { clip, seconds } = puchiPlayer.update(t, otanimClipFor(anim, name), bpm)
    const s = layoutScale * frame.drawScale * ppu
    const half = (150 * s) / 2
    const px = x + (mirrored ? 90 : -90) * s
    const py = y - 120 * s
    // The box in canvas pixels (y up): fitted there, the clip keeps its aspect whatever the
    // canvas's is (in clip space a wide canvas would squash it, a tall one narrow it); turned into
    // clip space below.
    const box: [number, number, number, number] = [
      px - half,
      height - (py + half),
      px + half,
      height - (py - half),
    ]
    const mesh = otanimMesh(anim, clip, seconds, box, mirrored)
    const n = mesh.positions.length / 2
    // Buffers kept and refilled; larger ones made (and the old freed) only when a frame needs more.
    let position = puchiAnimGeometry.getAttribute('position') as BufferAttribute | undefined
    let index = puchiAnimGeometry.getIndex()
    if (!position || position.count < n || !index || index.count < mesh.indices.length) {
      puchiAnimGeometry.dispose()
      const vertices = Math.max(n, 1024)
      const indices = Math.max(mesh.indices.length, 3072)
      const attr = (size: number) =>
        new BufferAttribute(new Float32Array(vertices * size), size).setUsage(DynamicDrawUsage)
      puchiAnimGeometry.setAttribute('position', attr(3))
      puchiAnimGeometry.setAttribute('uv', attr(2))
      puchiAnimGeometry.setAttribute('tint', attr(4))
      puchiAnimGeometry.setIndex(
        new BufferAttribute(new Uint32Array(indices), 1).setUsage(DynamicDrawUsage),
      )
      position = puchiAnimGeometry.getAttribute('position') as BufferAttribute
      index = puchiAnimGeometry.getIndex()!
    }
    const pos = position.array as Float32Array
    for (let i = 0; i < n; i++) {
      pos[3 * i] = (mesh.positions[2 * i] / width) * 2 - 1
      pos[3 * i + 1] = (mesh.positions[2 * i + 1] / height) * 2 - 1
    }
    ;(puchiAnimGeometry.getAttribute('uv').array as Float32Array).set(mesh.uvs)
    ;(puchiAnimGeometry.getAttribute('tint').array as Float32Array).set(mesh.colors)
    ;(index.array as Uint32Array).set(mesh.indices)
    for (const a of [
      position,
      puchiAnimGeometry.getAttribute('uv'),
      puchiAnimGeometry.getAttribute('tint'),
      index,
    ]) {
      ;(a as BufferAttribute).clearUpdateRanges()
      ;(a as BufferAttribute).needsUpdate = true
    }
    puchiAnimGeometry.setDrawRange(0, mesh.indices.length)
    puchiAnimMaterial.uniforms.map.value = texture
    puchiAnimMaterial.uniforms.premultiplied.value = anim.premultiplied ? 1 : 0
    renderer.render(puchiAnimScene, screenCamera)
  }

  function tick() {
    raf = requestAnimationFrame(tick)
    if (width <= 0 || height <= 0) return
    const t = now()
    if (t - drawnAt < minFrameMs) return
    drawnAt = t
    drawAt(t)
  }

  // Brings the Don to the time `t` (and the chart's beat, when there is one) and draws what
  // changed. True if the canvas was drawn.
  function drawAt(t: number, beat?: number): boolean {
    if (disposed || width <= 0 || height <= 0) return false
    if (animator && base) {
      if (beat !== undefined) animator.setBeat(beat)
      animator.update(t, t)
      // the one-shot went back to its loop: again, when the preview shows one state
      if (options.repeatMotion && motionIsOneShot && frozenAt === null && animator.isLooping)
        animator.setAnim(DonAnim[motion], t)
      const anim = animator.animIndex
      const frameIndex = animator.poseFrame
      if (
        outfit &&
        (posed.anim !== anim || posed.frame !== frameIndex || posed.outfit !== outfit)
      ) {
        pose(base.motions, anim, frameIndex)
        posed = { anim, frame: frameIndex, outfit }
        dirty = true
      }
      if (outfit && animator.face !== shownFace && outfit.faceCount > 0) {
        // the face sheet's cell, faces stacked top to bottom
        shownFace = animator.face
        const count = outfit.faceCount
        for (const rect of outfit.faceRects) rect.set(1, 1 / count, 0, shownFace / count)
        dirty = true
      }
    }
    const ss = ensureTarget()
    if (dirty) render3d(ss)
    // a puchichara is somewhere else at another time; at the same time the picture is the same
    const drawn = dirty || (outfit?.puchi != null && t !== compositedAt)
    if (drawn) {
      composite(ss, t)
      compositedAt = t
    }
    dirty = false
    return drawn
  }

  if (!external) raf = requestAnimationFrame(tick)

  return {
    setLook,
    setMotion(name, at) {
      motion = name
      if (at !== undefined) time = at
      if (animator) {
        animator.setAnim(DonAnim[name], now())
        motionIsOneShot = !animator.isLooping
        applyFrozen()
      }
    },
    setMirrored(value, at) {
      if (mirrored === value) return
      mirrored = value
      if (at !== undefined) time = at
      animator?.setMirror(value, now())
      applyFrozen()
      dirty = true
    },
    setBpm(value) {
      bpm = value
      if (animator) animator.bpm = value
    },
    freeze(progress) {
      frozenAt = progress
      applyFrozen()
    },
    draw(at, beat) {
      time = at
      return drawAt(at, beat)
    },
    jumped() {
      animator?.forgetBeat()
    },
    canvas,
    get running() {
      return animator ? (donMotionNames[baseAnim(animator.animIndex)] ?? null) : null
    },
    has(name): name is DonMotionName {
      return Object.hasOwn(DonAnim, name)
    },
    resize(w, h, ratio) {
      if (w === cssWidth && h === cssHeight && ratio === pixelRatio) return
      cssWidth = w
      cssHeight = h
      pixelRatio = ratio
      width = Math.max(0, Math.round(w * ratio))
      height = Math.max(0, Math.round(h * ratio))
      if (width > 0 && height > 0) renderer.setSize(width, height, false)
      dirty = true
    },
    get state() {
      return state
    },
    dispose() {
      if (disposed) return
      disposed = true
      cancelAnimationFrame(raf)
      outfit?.materials.forEach((m) => m.dispose())
      outfit = null
      for (const gpu of gpuParts.values()) disposePart(gpu)
      gpuParts.clear()
      puchiTextures.forEach((t) => t.dispose())
      paintTextures.forEach((s) => s.texture.dispose())
      faceTexture?.dispose()
      white.dispose()
      target?.dispose()
      quad.dispose()
      compositeMaterial.dispose()
      puchiMaterial.dispose()
      puchiAnimMaterial.dispose()
      puchiAnimGeometry.dispose()
      renderer.dispose()
      // frees the context now rather than at garbage collection (browsers keep only a few)
      renderer.forceContextLoss()
    },
  }
}

// The value at key, made the newest of the map (its order is the order of use).
function takeNewest<K, V>(map: Map<K, V>, key: K): V | undefined {
  const value = map.get(key)
  if (value !== undefined) {
    map.delete(key)
    map.set(key, value)
  }
  return value
}

// Frees and forgets the oldest of the map beyond `kept`.
export function trimOldest<K, V>(map: Map<K, V>, kept: number, free: (value: V) => void) {
  for (const [key, value] of map) {
    if (map.size <= kept) return
    free(value)
    map.delete(key)
  }
}

function srgbToLinear(c: number): number {
  return c <= 0.04045 ? c / 12.92 : Math.pow((c + 0.055) / 1.055, 2.4)
}

function fixed(mesh: Mesh): Mesh {
  mesh.matrixAutoUpdate = false
  mesh.frustumCulled = false
  return mesh
}

function noCull(mesh: Mesh): Mesh {
  mesh.frustumCulled = false
  return mesh
}

// The model's blend (YataiDON's CUSTOM_SEPARATE): colour SrcAlpha / 1-SrcAlpha, alpha One /
// 1-SrcAlpha, so the target holds colour multiplied by alpha.
function modelBlending() {
  return {
    blending: CustomBlending,
    blendSrc: SrcAlphaFactor,
    blendDst: OneMinusSrcAlphaFactor,
    blendSrcAlpha: OneFactor,
    blendDstAlpha: OneMinusSrcAlphaFactor,
    depthTest: true,
    depthWrite: true,
  } as const
}

function premultipliedBlending() {
  return {
    blending: CustomBlending,
    blendSrc: OneFactor,
    blendDst: OneMinusSrcAlphaFactor,
    blendSrcAlpha: OneFactor,
    blendDstAlpha: OneMinusSrcAlphaFactor,
  } as const
}

// glb pictures: as uploaded (glTF's top-left UV origin, straight alpha), sRGB (the game draws in
// linear space: sampled, filtered and mipmapped linear), mipmapped and trilinear (a costume's 1024
// px sheets are drawn a few hundred pixels tall), anisotropic as the game's quality level forces.
function setPictureSampling(texture: Texture, anisotropy: number) {
  texture.flipY = false
  texture.premultiplyAlpha = false
  texture.colorSpace = SRGBColorSpace
  texture.anisotropy = anisotropy
  texture.generateMipmaps = true
  texture.minFilter = LinearMipmapLinearFilter
  texture.magFilter = LinearFilter
  texture.wrapS = texture.wrapT = RepeatWrapping
}

// A face sheet as the face plates sample it: no mipmaps, clamped, one face a cell.
function faceSheetTexture(bitmap: ImageBitmap): Texture {
  const texture = new Texture(bitmap)
  texture.flipY = false
  texture.premultiplyAlpha = false
  texture.colorSpace = SRGBColorSpace
  texture.generateMipmaps = false
  texture.minFilter = LinearFilter
  texture.magFilter = LinearFilter
  texture.wrapS = texture.wrapT = ClampToEdgeWrapping
  texture.needsUpdate = true
  return texture
}

// Brings the part's face plates to `factor` times their own size, each about the centre of its box
// (YataiDON Chara3D::scale_face_planes); skinning then starts from those positions. A plate no
// joint moves is written into its geometry here.
export function scaleFacePlates(
  part: Pick<PartGpu, 'data' | 'sources' | 'faceScale'> & { geometries?: BufferGeometry[] },
  factor: number,
) {
  if (part.faceScale === factor) return
  part.faceScale = factor
  part.data.primitives.forEach((prim, p) => {
    if (part.data.materials[prim.material]?.face !== true) return
    const src = prim.positions
    let scaled = src
    if (factor !== 1 && src.length >= 3) {
      const min = [Infinity, Infinity, Infinity]
      const max = [-Infinity, -Infinity, -Infinity]
      for (let i = 0; i < src.length; i++) {
        min[i % 3] = Math.min(min[i % 3], src[i])
        max[i % 3] = Math.max(max[i % 3], src[i])
      }
      const centre = min.map((m, k) => (m + max[k]) / 2)
      scaled = new Float32Array(src.length)
      for (let i = 0; i < src.length; i++)
        scaled[i] = centre[i % 3] + (src[i] - centre[i % 3]) * factor
    }
    part.sources[p] = scaled
    const geometry = part.geometries?.[p]
    if (geometry && !(prim.joints && prim.weights && part.data.jointNames.length > 0)) {
      const attr = geometry.getAttribute('position') as BufferAttribute
      ;(attr.array as Float32Array).set(scaled)
      attr.needsUpdate = true
    }
  })
}

function imageTexture(bitmap: ImageBitmap, anisotropy: number): Texture {
  const texture = new Texture(bitmap)
  setPictureSampling(texture, anisotropy)
  texture.needsUpdate = true
  return texture
}

// The part's primitives in the pose of its skin matrices (the game's Chara3D.SkinPart): each vertex
// by the weighted sum of its joints' matrices; a vertex without weight keeps its bind position.
function skinPart(part: PartGpu) {
  const skin = part.skin
  const joints = part.jointMap.length
  part.data.primitives.forEach((prim, p) => {
    if (!prim.joints || !prim.weights || joints === 0) return
    const geometry = part.geometries[p]
    const posAttr = geometry.getAttribute('position') as BufferAttribute
    const nrmAttr = geometry.getAttribute('normal') as BufferAttribute
    const pos = posAttr.array as Float32Array
    const nrm = nrmAttr.array as Float32Array
    const src = part.sources[p]
    const srcN = prim.normals
    const n = src.length / 3
    const m = new Float64Array(12)
    for (let v = 0; v < n; v++) {
      m.fill(0)
      let total = 0
      for (let w = 0; w < 4; w++) {
        const weight = prim.weights[v * 4 + w]
        if (weight <= 0) continue
        const j = prim.joints[v * 4 + w]
        if (j >= joints) continue
        const o = j * 16
        // columns 0..2 (rotation/scale) and 3 (translation), rows 0..2
        m[0] += skin[o] * weight
        m[1] += skin[o + 1] * weight
        m[2] += skin[o + 2] * weight
        m[3] += skin[o + 4] * weight
        m[4] += skin[o + 5] * weight
        m[5] += skin[o + 6] * weight
        m[6] += skin[o + 8] * weight
        m[7] += skin[o + 9] * weight
        m[8] += skin[o + 10] * weight
        m[9] += skin[o + 12] * weight
        m[10] += skin[o + 13] * weight
        m[11] += skin[o + 14] * weight
        total += weight
      }
      const i = v * 3
      const x = src[i]
      const y = src[i + 1]
      const z = src[i + 2]
      const nx = srcN[i]
      const ny = srcN[i + 1]
      const nz = srcN[i + 2]
      if (total <= 0) {
        pos[i] = x
        pos[i + 1] = y
        pos[i + 2] = z
        nrm[i] = nx
        nrm[i + 1] = ny
        nrm[i + 2] = nz
        continue
      }
      pos[i] = m[0] * x + m[3] * y + m[6] * z + m[9]
      pos[i + 1] = m[1] * x + m[4] * y + m[7] * z + m[10]
      pos[i + 2] = m[2] * x + m[5] * y + m[8] * z + m[11]
      nrm[i] = m[0] * nx + m[3] * ny + m[6] * nz
      nrm[i + 1] = m[1] * nx + m[4] * ny + m[7] * nz
      nrm[i + 2] = m[2] * nx + m[5] * ny + m[8] * nz
    }
    posAttr.needsUpdate = true
    nrmAttr.needsUpdate = true
  })
}
