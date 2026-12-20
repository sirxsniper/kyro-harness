package remote

// qrReference is, for each of qrSamples and each mask, the first 8 bytes
// (hex) of the SHA-256 of the reference encoder's matrix: segno 1.6.6 at
// level M in byte mode, with the padding bits the standard gives (segno
// adds a whole zero byte where the bits already end on a byte; a reader
// reads both the same).
var qrReference = [4][8]string{
	{"9c69e5f92b310f95", "584fff58046f406b", "0dd4b05782a25a9c", "8975bdf793d0d64c", "1657d0bfa0edbbfe", "c72b936dfe48b7cd", "8de6ddb2ff016148", "4c87b64957133dc7"},
	{"121ebf9e78ac00aa", "7d44655ec7c56a94", "ad321c0f8fca114c", "6c92abb2f6923b72", "11b35598121943fd", "26d532f8e04ab081", "57e3fbd7057e618c", "81f594d35911bb60"},
	{"1c53b8835464bf81", "f2ea10f913b40426", "f0fac90d61c2a156", "1ab4bb9a95eadf06", "e17ea7195e46838b", "b8f6e79e1b65a9ba", "37340b674487a66d", "95b5084f7e9e27ae"},
	{"b8d70776355b0b85", "a15d961611aad54c", "e3f7ee9b63bd1d00", "fc579ab8f401c76a", "890269c90bf8ce3d", "defcb8cc118d3724", "7a8aa394ecacc468", "69f50c1609117b66"},
}
