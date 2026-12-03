package util

import(
	"fmt"
	"path/filepath"
	"os/exec"
	"errors"
	"os"
)

var errCode42Content = []byte("export function w $main() {\n@start\nret 42\n}");

func CreateTempDir() (string, error) {
	return os.MkdirTemp("", "neri-*")
}

func BuildSsaFile(tmpDir string) (string,error) {
	outFile := filepath.Join(tmpDir, "out.ssa");
	
	err := os.WriteFile(outFile, errCode42Content, 0644)

	// Write error
	if err != nil {
		fmt.Printf("Error writing file: %v\n", err)
		return "", err
	}

	fmt.Println("File written successfully.")
	return outFile,nil
}

func BuildSFile(tmpDir, ssaPath string) (string,error) {
	asmPath := filepath.Join(tmpDir, "out.s");
	err := exec.Command("qbe", ssaPath, "-o", asmPath).Run()
	return asmPath, err
}

func LinkAndExec(tmpDir, asmPath string) (int, error) {
	binPath := filepath.Join(tmpDir, "out");
	ccErr := exec.Command("cc", asmPath, "-o", binPath).Run()
	if(ccErr!=nil) {
		fmt.Printf("Compilation unsuccessful due to %s",ccErr)
		return -1, ccErr
	}
	err:= exec.Command(binPath).Run()
	if (err==nil){
		return 0,nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) { 
		return exitErr.ExitCode(), nil 
	}
	return -1,err
}

func ExecBin() (int,error){
	tmpDir, dirErr := CreateTempDir();
	defer os.RemoveAll(tmpDir)

	// Random error?
	if(dirErr!=nil) {
		fmt.Printf("Compilation unsuccessful due to %s",dirErr)
		return -1, dirErr
	}

	ssaPath, ssaErr := BuildSsaFile(tmpDir)

	// Random error?
	if(ssaErr!=nil) {
		fmt.Printf("Compilation unsuccessful due to %s",ssaErr)
		return -1, ssaErr
	}

	asmPath, asmErr := BuildSFile(tmpDir, ssaPath)

	// Random error?
	if(asmErr!=nil) {
		fmt.Printf("Compilation unsuccessful due to %s",asmErr)
		return -1, asmErr
	}

	ret,err := LinkAndExec(tmpDir, asmPath)
	return ret,err
}

