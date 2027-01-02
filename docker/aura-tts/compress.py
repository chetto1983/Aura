"""compress.py IN.onnx OUT.onnx: 8-bit weights in blocks of 32, computed on the CPU in int8.

Measured 2027-01-02 on nine Italian sentences: a recogniser misread 5 words of 92, against 3 with
the full weights. Whole-matrix int8 (quantize_dynamic) made a sentence unintelligible.
"""

import sys

import onnx
from onnxruntime.quantization.matmul_nbits_quantizer import DefaultWeightOnlyQuantConfig, MatMulNBitsQuantizer

config = DefaultWeightOnlyQuantConfig(block_size=32, is_symmetric=True, accuracy_level=4, bits=8)
quantizer = MatMulNBitsQuantizer(onnx.load(sys.argv[1]), algo_config=config)
quantizer.process()
quantizer.model.save_model_to_file(sys.argv[2], False)
