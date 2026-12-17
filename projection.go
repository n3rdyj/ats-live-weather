package main

import "math"

// Official SCS Software ATS climate.sii Lambert Conformal Conic parameters.
const (
	atsLat1Deg   = 33.0
	atsLat2Deg   = 45.0
	atsLat0Deg   = 39.0
	atsLon0Deg   = -96.0
	atsMapFacZ   = -1.7706234e-4
	atsMapFacX   = 1.76689948e-4
	degToRad     = math.Pi / 180.0
	radToDeg     = 180.0 / math.Pi
	earthRadiusK = 6371.0
)

var (
	lccN    float64
	lccF    float64
	lccRho0 float64
)

func init() {
	lat1 := atsLat1Deg * degToRad
	lat2 := atsLat2Deg * degToRad
	lat0 := atsLat0Deg * degToRad

	lccN = math.Log(math.Cos(lat1)/math.Cos(lat2)) /
		math.Log(math.Tan(math.Pi/4.0+lat2/2.0)/math.Tan(math.Pi/4.0+lat1/2.0))
	lccF = (math.Cos(lat1) * math.Pow(math.Tan(math.Pi/4.0+lat1/2.0), lccN)) / lccN
	lccRho0 = lccF / math.Pow(math.Tan(math.Pi/4.0+lat0/2.0), lccN)
}

// ATSToLatLon converts ATS world coordinates (X, Z) into real-world WGS84 (lat, lon) degrees.
func ATSToLatLon(x, z float64) (float64, float64) {
	px := (x * atsMapFacX) * degToRad
	py := (z * atsMapFacZ) * degToRad

	dy := lccRho0 - py
	rho := math.Copysign(math.Hypot(px, dy), lccN)
	if rho == 0 {
		if lccN > 0 {
			return 90.0, atsLon0Deg
		}
		return -90.0, atsLon0Deg
	}

	theta := math.Atan2(px, dy)
	lat := 2.0*math.Atan(math.Pow(lccF/rho, 1.0/lccN)) - math.Pi/2.0
	lon := atsLon0Deg*degToRad + theta/lccN
	return lat * radToDeg, lon * radToDeg
}

// LatLonToATS converts real-world (lat, lon) degrees into ATS world coordinates (X, Z).
func LatLonToATS(latDeg, lonDeg float64) (float64, float64) {
	lat := latDeg * degToRad
	lon := lonDeg * degToRad

	rho := lccF / math.Pow(math.Tan(math.Pi/4.0+lat/2.0), lccN)
	theta := lccN * (lon - atsLon0Deg*degToRad)
	px := rho * math.Sin(theta)
	py := lccRho0 - rho*math.Cos(theta)

	x := (px * radToDeg) / atsMapFacX
	z := (py * radToDeg) / atsMapFacZ
	return x, z
}

// HaversineKm computes the great-circle distance in kilometers between two GPS points.
func HaversineKm(lat1, lon1, lat2, lon2 float64) float64 {
	phi1 := lat1 * degToRad
	phi2 := lat2 * degToRad
	dPhi := (lat2 - lat1) * degToRad
	dLam := (lon2 - lon1) * degToRad

	a := math.Sin(dPhi/2)*math.Sin(dPhi/2) +
		math.Cos(phi1)*math.Cos(phi2)*math.Sin(dLam/2)*math.Sin(dLam/2)
	return 2.0 * earthRadiusK * math.Atan2(math.Sqrt(a), math.Sqrt(1.0-a))
}
