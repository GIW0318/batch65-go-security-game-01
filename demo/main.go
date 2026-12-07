// Command ssao-demo exercises the task.SsaoKernelEvaluator end to end and
// prints the numbers requested by the task report: occlusion rates for a
// flat unoccluded plane and a one-sided wall scene, the per-pixel quarter
// rotation phases across frame ids, and a bilateral-blur before/after
// comparison.
package main

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"

	task "gsb/batch65-go-game-render-07"
)

func demoConfig() task.SsaoConfig {
	return task.SsaoConfig{
		Radius:             0.6,
		Intensity:          1.0,
		MaxSamplesPerPixel: 8,
		MaxPixelsPerFrame:  100000,
		BlurRadius:         1,
		DepthRange:         1.0,
		BackgroundDepth:    -1,
	}
}

// asymmetricKernel is a small hemisphere-ish kernel clustered toward the
// +x/+y quadrant so quarter-turn rotation visibly sweeps the sampling
// pattern between frames.
func asymmetricKernel() []task.KernelSample {
	return []task.KernelSample{
		{OffsetX: 1, OffsetY: 0, DepthBias: -0.10},
		{OffsetX: 2, OffsetY: 0, DepthBias: -0.18},
		{OffsetX: 1, OffsetY: 1, DepthBias: -0.14},
		{OffsetX: 2, OffsetY: 1, DepthBias: -0.22},
		{OffsetX: 0, OffsetY: 1, DepthBias: -0.12},
		{OffsetX: 0, OffsetY: 2, DepthBias: -0.20},
		{OffsetX: 1, OffsetY: -1, DepthBias: -0.16},
		{OffsetX: -1, OffsetY: 1, DepthBias: -0.24},
	}
}

func flatFrame(width, height int, depth float64, frameID int) task.SsaoFrame {
	depths := make([]float64, width*height)
	for i := range depths {
		depths[i] = depth
	}
	return task.SsaoFrame{FrameID: frameID, Width: width, Height: height, Depth: depths}
}

// wallFrame builds a floor at depth 1.0 with a closer one-sided wall strip
// (columns wallFrom..width-1) at depth wallDepth. Smaller depth means closer
// to the camera, matching the evaluator's depth convention.
func wallFrame(width, height, wallFrom int, wallDepth float64, frameID int) task.SsaoFrame {
	depths := make([]float64, width*height)
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			depth := 1.0
			if x >= wallFrom {
				depth = wallDepth
			}
			depths[y*width+x] = depth
		}
	}
	return task.SsaoFrame{FrameID: frameID, Width: width, Height: height, Depth: depths}
}

func printGrid(title string, result task.SsaoResult) {
	fmt.Printf("%s (%dx%d, frame=%d)\n", title, result.Width, result.Height, result.FrameID)
	fmt.Print("      x→")
	for x := 0; x < result.Width; x++ {
		fmt.Printf("%6d", x)
	}
	fmt.Println()
	for y := 0; y < result.Height; y++ {
		fmt.Printf("  y=%2d ", y)
		for x := 0; x < result.Width; x++ {
			value := result.Occlusion[y*result.Width+x]
			if !result.Evaluated[y*result.Width+x] {
				fmt.Print("     -")
				continue
			}
			fmt.Printf("%6.3f", value)
		}
		fmt.Println()
	}
	fmt.Println()
}

func heatGrid(result task.SsaoResult) string {
	ramp := " .:-=+*#%@"
	var builder strings.Builder
	for y := 0; y < result.Height; y++ {
		for x := 0; x < result.Width; x++ {
			index := y*result.Width + x
			if !result.Evaluated[index] {
				builder.WriteString("?")
				continue
			}
			value := math.Max(0, math.Min(1, result.Occlusion[index]))
			level := int(math.Round(value * float64(len(ramp)-1)))
			builder.WriteByte(ramp[level])
		}
		builder.WriteByte('\n')
	}
	return builder.String()
}

func maxOcclusion(result task.SsaoResult) float64 {
	maximum := 0.0
	for _, value := range result.Occlusion {
		if value > maximum {
			maximum = value
		}
	}
	return maximum
}

func main() {
	fmt.Println("======================================================================")
	fmt.Println(" SSAO kernel evaluator — deterministic behaviour report")
	fmt.Println(" module gsb/batch65-go-game-render-07 · package task")
	fmt.Println("======================================================================")

	// ------------------------------------------------------------------
	// 0. Rotation phases: phase(x,y,f) = (x + y + f) mod 4.
	// ------------------------------------------------------------------
	fmt.Println("\n[1] Per-pixel quarter-turn phase vs frame id")
	fmt.Println("    phase = (x + y + frameID) mod 4 ; +1 phase = one quarter turn")
	pixels := [][2]int{
		{6, 2}, {7, 2}, {8, 2}, {9, 2}, {10, 2}, {11, 2},
		{6, 3}, {7, 3}, {8, 3}, {9, 3}, {10, 3}, {11, 3},
		{0, 0}, {1, 0}, {0, 1}, {1, 1},
	}
	phaseEval := task.NewSsaoKernelEvaluator(task.SsaoConfig{})
	fmt.Print("    pixel (x,y) |")
	for frameID := 0; frameID <= 4; frameID++ {
		fmt.Printf(" frame%d", frameID)
	}
	fmt.Println()
	fmt.Print("    ------------+")
	for range 5 {
		fmt.Print("------")
	}
	fmt.Println()
	for _, pixel := range pixels {
		x, y := pixel[0], pixel[1]
		fmt.Printf("    (%2d,%2d)     |", x, y)
		for frameID := 0; frameID <= 4; frameID++ {
			fmt.Printf("   %d  ", phaseEval.RotationQuarter(x, y, frameID))
		}
		fmt.Println()
	}
	fmt.Println("    (pixels x=10,11 are the wall strip in scenario 2; the phase")
	fmt.Println("     advances by exactly one per frame and wraps 3 -> 0.)")

	// ------------------------------------------------------------------
	// Scenario A: flat unoccluded plane.
	// ------------------------------------------------------------------
	fmt.Println("\n[2] Scenario A — flat unoccluded plane (8x8, depth = 1.0)")
	planeEval := task.NewSsaoKernelEvaluator(demoConfig())
	if err := planeEval.SetKernel(asymmetricKernel()); err != nil {
		panic(err)
	}
	planeFrame := flatFrame(8, 8, 1.0, 0)
	planeResult, err := planeEval.Evaluate(planeFrame)
	if err != nil {
		panic(err)
	}
	printGrid("Occlusion before blur", planeResult)
	fmt.Printf("    max occlusion over the plane = %.6f\n", maxOcclusion(planeResult))
	fmt.Printf("    stats after frame 0: %+v\n", planeEval.Stats())
	fmt.Print("    max occlusion for frame ids 0..3 (camera move / phase sweep):")
	for frameID := 0; frameID <= 3; frameID++ {
		frame := flatFrame(8, 8, 1.0, frameID)
		result, err := planeEval.Evaluate(frame)
		if err != nil {
			panic(err)
		}
		fmt.Printf(" f%d=%.4f", frameID, maxOcclusion(result))
	}
	fmt.Println("  -> flat wall stays clean for every phase; no grey dirty patches.")

	// ------------------------------------------------------------------
	// Scenario B: one-sided occlusion (floor + closer wall strip).
	// ------------------------------------------------------------------
	fmt.Println("\n[3] Scenario B — one-sided occlusion: 12x6 floor depth 1.0,")
	fmt.Println("    right wall strip x=10..11 at depth 0.55 (closer to camera)")
	wallEval := task.NewSsaoKernelEvaluator(demoConfig())
	if err := wallEval.SetKernel(asymmetricKernel()); err != nil {
		panic(err)
	}
	wallFrame0 := wallFrame(12, 6, 10, 0.55, 0)
	raw0, err := wallEval.Evaluate(wallFrame0)
	if err != nil {
		panic(err)
	}
	printGrid("Raw SSAO occlusion (frame 0, before bilateral blur)", raw0)
	fmt.Println("    heat map (ramp ' .:-=+*#%@', higher = darker):")
	fmt.Println(indent(heatGrid(raw0), "      "))

	blurred0, err := wallEval.Blur(wallFrame0, raw0)
	if err != nil {
		panic(err)
	}
	printGrid("Bilateral-blurred occlusion (radius=1, DepthRange=1.0)", blurred0)
	fmt.Println("    heat map after blur:")
	fmt.Println(indent(heatGrid(blurred0), "      "))

	// Focused cross-section along y=3 with phases and before/after values.
	fmt.Println("[4] Cross-section y=3 — phase and blur before/after per pixel")
	fmt.Println("     x | phase(f0) | raw(f0) | blurred | depth")
	for x := 0; x < 12; x++ {
		raw, _ := wallEval.OcclusionAt(raw0, x, 3)
		blur, _ := wallEval.OcclusionAt(blurred0, x, 3)
		depth := wallFrame0.Depth[3*12+x]
		fmt.Printf("    %2d |    %d     | %7.4f | %7.4f | %.2f\n",
			x, wallEval.RotationQuarter(x, 3, 0), raw, blur, depth)
	}

	// Frame-to-frame deterministic rotation of the band profile.
	fmt.Println("\n[5] Deterministic phase sweep — raw profile row y=3, x=6..11")
	fmt.Println("     frame | phase(x=8,y=3) | raw occlusion x=6..11")
	for frameID := 0; frameID <= 3; frameID++ {
		frame := wallFrame(12, 6, 10, 0.55, frameID)
		result, err := wallEval.Evaluate(frame)
		if err != nil {
			panic(err)
		}
		profile := make([]string, 0, 6)
		for x := 6; x <= 11; x++ {
			value, _ := wallEval.OcclusionAt(result, x, 3)
			profile = append(profile, fmt.Sprintf("%.3f", value))
		}
		fmt.Printf("     f%d    |       %d        | [%s]\n",
			frameID, wallEval.RotationQuarter(8, 3, frameID), strings.Join(profile, ", "))
	}

	// Determinism: same frame twice and a second independent evaluator.
	again, err := wallEval.Evaluate(wallFrame0)
	if err != nil {
		panic(err)
	}
	independent := task.NewSsaoKernelEvaluator(demoConfig())
	if err := independent.SetKernel(asymmetricKernel()); err != nil {
		panic(err)
	}
	independentResult, err := independent.Evaluate(wallFrame0)
	if err != nil {
		panic(err)
	}
	fmt.Printf("\n[6] Determinism: repeat same frame DeepEqual=%v; fresh evaluator DeepEqual=%v\n",
		reflect.DeepEqual(raw0, again), reflect.DeepEqual(raw0, independentResult))
	fmt.Printf("    wall evaluator stats: %+v\n", wallEval.Stats())

	// Snapshot / restore round trip and malformed payload rejection.
	data, err := wallEval.Snapshot()
	if err != nil {
		panic(err)
	}
	restored := task.NewSsaoKernelEvaluator(task.SsaoConfig{Radius: 99})
	if err := restored.Restore(data); err != nil {
		panic(err)
	}
	lastWant, _ := wallEval.LastResult()
	lastGot, ok := restored.LastResult()
	fmt.Printf("[7] Snapshot round-trip: stats equal=%v, kernel equal=%v, lastResult ok=%v DeepEqual=%v\n",
		restored.Stats() == wallEval.Stats(),
		reflect.DeepEqual(restored.Kernel(), wallEval.Kernel()),
		ok, reflect.DeepEqual(lastGot, lastWant))
	beforeStats := restored.Stats()
	err = restored.Restore([]byte("not-an-ssao-snapshot"))
	fmt.Printf("    malformed restore error is ErrBadSnapshot=%v; state unchanged=%v\n",
		errors.Is(err, task.ErrBadSnapshot), restored.Stats() == beforeStats)

	// ------------------------------------------------------------------
	// 8. Worked bilateral-weight trace for the peak boundary pixel (9,3).
	// ------------------------------------------------------------------
	fmt.Println("\n[8] Worked bilateral weights at centre (x=9,y=3), depth=1.0, DepthRange=1.0")
	type neighborTrace struct {
		x, y               int
		depth, raw, weight float64
	}
	trace := make([]neighborTrace, 0, 8)
	weightSum := 0.0
	weightedSum := 0.0
	for ny := 2; ny <= 4; ny++ {
		for nx := 8; nx <= 10; nx++ {
			if nx == 9 && ny == 3 {
				continue
			}
			depth := wallFrame0.Depth[ny*12+nx]
			raw, _ := wallEval.OcclusionAt(raw0, nx, ny)
			diff := math.Abs(depth - 1.0)
			weight := 1 - diff/1.0
			if weight < 0 {
				weight = 0
			}
			weightSum += weight
			weightedSum += weight * raw
			trace = append(trace, neighborTrace{nx, ny, depth, raw, weight})
		}
	}
	fmt.Println("     neighbour (x,y) | depth | raw occ | weight=1-|d-dc|/Range")
	for _, item := range trace {
		fmt.Printf("     (%2d,%2d)        | %.2f  |  %.4f  | %.2f\n",
			item.x, item.y, item.depth, item.raw, item.weight)
	}
	fmt.Printf("     sumW=%.2f  sum(w*occ)=%.4f  blurred(9,3)=%.4f (library returned %.4f)\n",
		weightSum, weightedSum, weightedSum/weightSum, mustOcclusion(blurred0, 9, 3))

	fmt.Println("\nDone.")
}

func indent(text, prefix string) string {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	for i, line := range lines {
		lines[i] = prefix + line
	}
	return strings.Join(lines, "\n") + "\n"
}

func mustOcclusion(result task.SsaoResult, x, y int) float64 {
	value, ok := task.NewSsaoKernelEvaluator(task.SsaoConfig{}).OcclusionAt(result, x, y)
	if !ok {
		panic("occlusion coordinate out of range")
	}
	return value
}
