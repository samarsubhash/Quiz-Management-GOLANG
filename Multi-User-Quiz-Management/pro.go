package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"sort"
	"math/rand"
	"time"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

/* ERRORS */

var ErrEmptyInput = errors.New("input cannot be empty")
var ErrInvalidSelection = errors.New("invalid selection")
var ErrInvalidUserCount = errors.New("invalid user count")

type InputError struct {
	Value string
	Code  int
}

func (e InputError) Error() string {
	return fmt.Sprintf("ID: %d | User typed: '%s' (Invalid)", e.Code, e.Value)
}

/* STRUCTS */

type Question struct {
	Text          string   `json:"Text"`
	Options       []string `json:"Options"`
	CorrectAnswer int      `json:"CorrectAnswer"`
}

type UserSession struct {
	Name  string `json:"name"`
	Score int    `json:"score"`
}

type AuthRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type FinishRequest struct {
	Users []UserSession `json:"users"`
}

/* AUTH STRUCTS */

type UserAccount struct {
	Username  string `json:"username"`
	Password  string `json:"password"` // Stores hash
	HighScore int    `json:"high_score"`
}

var UserDBPath = "users.json"

/* AUTH LOGIC */

func loadUsers() ([]UserAccount, error) {
	data, err := os.ReadFile(UserDBPath)
	if err != nil {
		if os.IsNotExist(err) {
			return []UserAccount{}, nil
		}
		return nil, err
	}
	var users []UserAccount
	err = json.Unmarshal(data, &users)
	return users, err
}

func saveUsers(users []UserAccount) error {
	data, err := json.MarshalIndent(users, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(UserDBPath, data, 0644)
}

/* CONCURRENCY */

func syncScores(u UserSession, resultsChan chan<- string) {
	// Simulate background processing
	resultsChan <- fmt.Sprintf("✅ Background sync complete for %s with score %d", u.Name, u.Score)
}

// 2-level structure: Field -> Topic -> Questions
var quizData map[string]map[string][]Question

type APIQuestion struct {
	Category         string   `json:"category"`
	CorrectAnswer    string   `json:"correctAnswer"`
	IncorrectAnswers []string `json:"incorrectAnswers"`
	Question         struct {
		Text string `json:"text"`
	} `json:"question"`
	Difficulty string `json:"difficulty"`
}

func fetchTriviaQuestions() error {
	resp, err := http.Get("https://the-trivia-api.com/v2/questions?limit=50&types=text_choice")
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	var apiQs []APIQuestion
	if err := json.NewDecoder(resp.Body).Decode(&apiQs); err != nil {
		return err
	}

	rand.Seed(time.Now().UnixNano())

	data := make(map[string]map[string][]Question)

	for _, q := range apiQs {
		categoryStr := strings.ReplaceAll(q.Category, "_", " ")
		category := strings.Title(categoryStr)
		
		topic := strings.Title(q.Difficulty)
		if topic == "" {
			topic = "General"
		}

		if data[category] == nil {
			data[category] = make(map[string][]Question)
		}

		options := append([]string{}, q.IncorrectAnswers...)
		options = append(options, q.CorrectAnswer)

		rand.Shuffle(len(options), func(i, j int) {
			options[i], options[j] = options[j], options[i]
		})

		var correctIndex int
		for i, opt := range options {
			if opt == q.CorrectAnswer {
				correctIndex = i + 1
				break
			}
		}

		question := Question{
			Text:          q.Question.Text,
			Options:       options,
			CorrectAnswer: correctIndex,
		}

		data[category][topic] = append(data[category][topic], question)
	}

	quizData = data
	return nil
}

/* API HANDLERS */

func registerHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req AuthRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if req.Username == "" || req.Password == "" {
		http.Error(w, "Username and password cannot be empty", http.StatusBadRequest)
		return
	}

	users, err := loadUsers()
	if err != nil {
		http.Error(w, "Error loading users database", http.StatusInternalServerError)
		return
	}

	for _, u := range users {
		if u.Username == req.Username {
			http.Error(w, "Username already exists", http.StatusConflict)
			return
		}
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		http.Error(w, "Error saving password", http.StatusInternalServerError)
		return
	}

	users = append(users, UserAccount{Username: req.Username, Password: string(hash)})
	if err := saveUsers(users); err != nil {
		http.Error(w, "Error saving user", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(map[string]string{"message": "Registration successful"})
}

func loginHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req AuthRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	users, err := loadUsers()
	if err != nil {
		http.Error(w, "Error loading users database", http.StatusInternalServerError)
		return
	}

	for _, u := range users {
		if u.Username == req.Username {
			err := bcrypt.CompareHashAndPassword([]byte(u.Password), []byte(req.Password))
			if err == nil {
				json.NewEncoder(w).Encode(UserSession{Name: req.Username, Score: 0})
				return
			}
			http.Error(w, "Invalid password", http.StatusUnauthorized)
			return
		}
	}

	http.Error(w, "User not found", http.StatusNotFound)
}

func quizHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(quizData)
}

func statsHandler(w http.ResponseWriter, r *http.Request) {
	users, err := loadUsers()
	if err != nil {
		http.Error(w, "Error loading users database", http.StatusInternalServerError)
		return
	}

	maxScore := 0
	for _, u := range users {
		if u.HighScore > maxScore {
			maxScore = u.HighScore
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"globalHighScore": maxScore,
	})
}

func finishHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req FinishRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	allUsers := req.Users

	// Sort globally
	sort.Slice(allUsers, func(i, j int) bool {
		return allUsers[i].Score > allUsers[j].Score
	})

	fmt.Println("\n--- FINAL RANKINGS (API) ---")
	for i, u := range allUsers {
		fmt.Printf("%d. %s - %d pts\n", i+1, u.Name, u.Score)
	}

	if len(allUsers) > 0 {
		fmt.Printf("\n🏆 Winner: %s with %d pts! Congratulations!\n", allUsers[0].Name, allUsers[0].Score)
	}

	// Concurrency Demo Output
	fmt.Println("\n--- Background Score Sync (API) ---")
	resultsChan := make(chan string, len(allUsers))
	for _, u := range allUsers {
		go syncScores(u, resultsChan)
	}
	for i := 0; i < len(allUsers); i++ {
		fmt.Println(<-resultsChan)
	}

	// Update persistent high scores
	dbUsers, err := loadUsers()
	if err == nil {
		updated := false
		for _, sessionUser := range allUsers {
			for i, dbUser := range dbUsers {
				if dbUser.Username == sessionUser.Name {
					if sessionUser.Score > dbUser.HighScore {
						dbUsers[i].HighScore = sessionUser.Score
						updated = true
					}
					break
				}
			}
		}
		if updated {
			saveUsers(dbUsers)
		}
	}

	json.NewEncoder(w).Encode(map[string]interface{}{
		"message": "Scores saved and synced successfully",
		"ranking": allUsers,
	})
}

// Ensure the HTML has the same UI look with glass interactions
const indexHTML = `
<!DOCTYPE html>
<html lang="en">
<head>
    <meta charset="UTF-8">
    <meta name="viewport" content="width=device-width, initial-scale=1.0">
    <title>Sleek Quiz App</title>
    <!-- Load React -->
    <script src="https://unpkg.com/react@18/umd/react.production.min.js" crossorigin></script>
    <script src="https://unpkg.com/react-dom@18/umd/react-dom.production.min.js" crossorigin></script>
    <!-- Load Babel for JSX -->
    <script src="https://unpkg.com/@babel/standalone/babel.min.js"></script>
    <!-- Load Tailwind CSS -->
    <script src="https://cdn.tailwindcss.com"></script>
    <link href="https://fonts.googleapis.com/css2?family=Inter:wght@300;400;500;600;700&display=swap" rel="stylesheet">
    <!-- Feather Icons -->
    <script src="https://unpkg.com/feather-icons"></script>
    <style>
        body {
            font-family: 'Inter', sans-serif;
            background: #fdfdfd;
            min-height: 100vh;
            color: #111;
        }
        /* Removed excessive blurred glass since we are on flat white now, but kept custom scrollbars */
        .smooth-shadow {
            box-shadow: 0 4px 15px rgba(0,0,0,0.05);
        }
        /* Custom scrollbar */
        ::-webkit-scrollbar {
            width: 8px;
        }
        ::-webkit-scrollbar-track {
            background: transparent;
        }
        ::-webkit-scrollbar-thumb {
            background: rgba(255, 255, 255, 0.8);
            border-radius: 4px;
        }
    </style>
</head>
<body class="flex justify-center items-center m-0 p-0 h-screen w-screen bg-cover overflow-y-auto overflow-x-hidden antialiased bg-gray-50">

<div id="root" class="w-full flex justify-center items-center min-h-screen relative border-0 rounded-none sm:p-4"></div>

<script type="text/babel">
    const { useState, useEffect, useRef } = React;

    const Button = ({ children, onClick, variant = 'primary', className = '' }) => {
        const baseStyle = "w-full py-4 rounded-[24px] font-bold text-lg transition-all duration-300 transform active:scale-95";
        const variants = {
            primary: "bg-blue-500 text-white shadow-[0_10px_20px_rgba(59,130,246,0.3)] hover:bg-blue-600 hover:shadow-[0_15px_30px_rgba(59,130,246,0.4)]",
            secondary: "glass-panel text-blue-600 hover:bg-white/90",
            outline: "border-2 border-blue-500 text-blue-500 bg-transparent hover:bg-blue-50"
        };
        return (
            <button onClick={onClick} className={baseStyle + ' ' + variants[variant] + ' ' + className}>
                {children}
            </button>
        );
    };

    const Input = ({ type = "text", placeholder, value, onChange }) => (
        <input 
            type={type} 
            placeholder={placeholder} 
            value={value} 
            onChange={onChange}
            className="w-full px-5 py-4 rounded-xl bg-gray-50 border border-gray-200 focus:outline-none focus:ring-2 focus:ring-blue-500 focus:bg-white transition-all text-gray-800 placeholder-gray-400 font-medium"
        />
    );

    const ProgressBar = ({ value, max }) => {
        const percentage = Math.round((value / max) * 100) || 0;
        return (
            <div className="w-full mb-8">
                <div className="flex justify-between text-xs font-bold text-blue-500 uppercase tracking-widest mb-3">
                    <span>Progress</span>
                    <span>{percentage}%</span>
                </div>
                <div className="w-full h-3 bg-gray-100 rounded-full overflow-hidden">
                    <div 
                        className="h-full bg-blue-500 rounded-full transition-all duration-500 shadow-sm"
                        style={{ width: percentage + '%' }}
                    ></div>
                </div>
            </div>
        );
    };

    const App = () => {
        const [step, setStep] = useState('setup'); // setup, auth, dashboard, topic, quiz, results
        const [totalUsers, setTotalUsers] = useState(1);
        const [activeSessions, setActiveSessions] = useState([]); // Array of {name, score}
        const [currentUserIndex, setCurrentUserIndex] = useState(0); // Who is playing setup/quiz right now
        
        const [quizData, setQuizData] = useState({});
        const [completedTopics, setCompletedTopics] = useState({}); // "Field:Topic": true
        
        // Active selections
        const [selectedField, setSelectedField] = useState(null);
        const [selectedTopic, setSelectedTopic] = useState(null);
        
        // Load quiz data
        useEffect(() => {
            fetch('/api/quiz')
                .then(r => r.json())
                .then(data => setQuizData(data));
        }, []);

        useEffect(() => {
            if (window.feather) {
                feather.replace();
            }
        });

        const handleSetup = (count) => {
            setTotalUsers(count);
            setStep('auth');
            setCurrentUserIndex(0);
        };

        const handleAuthSuccess = (session) => {
            const newSessions = [...activeSessions, session];
            setActiveSessions(newSessions);
            if (newSessions.length < totalUsers) {
                setCurrentUserIndex(newSessions.length);
            } else {
                // Everyone logged in, start game
                setCurrentUserIndex(0);
                setStep('dashboard');
                setCompletedTopics({});
            }
        };

        const getTotalTopics = () => {
            let count = 0;
            Object.values(quizData).forEach(field => {
                count += Object.keys(field).length;
            });
            return count;
        };

        const handleTopicFinished = (pointsGained) => {
            // Add points
            const newSessions = [...activeSessions];
            newSessions[currentUserIndex].score += pointsGained;
            setActiveSessions(newSessions);

            // Mark topic complete
            const topicKey = selectedField + ':' + selectedTopic;
            const newCompleted = { ...completedTopics, [topicKey]: true };
            setCompletedTopics(newCompleted);

            // Check if all topics are done for this user
            if (Object.keys(newCompleted).length === getTotalTopics()) {
                // Next user's turn
                if (currentUserIndex + 1 < totalUsers) {
                    setCurrentUserIndex(currentUserIndex + 1);
                    setCompletedTopics({});
                    setStep('dashboard');
                } else {
                    // Everyone is done!
                    setStep('results');
                }
            } else {
                setStep('dashboard');
            }
        };

        const handleSkipTurn = () => {
            // Checks if all users are done by immediately skipping the current user.
            if (currentUserIndex + 1 < totalUsers) {
                setCurrentUserIndex(currentUserIndex + 1);
                setCompletedTopics({});
                setStep('dashboard');
            } else {
                setStep('results');
            }
        };

        // Screen Components
        const SetupScreen = () => {
            const [count, setCount] = useState(2);
            return (
                <div className="flex flex-col items-center justify-center p-12 h-full w-full max-w-md mx-auto bg-white border border-gray-100 shadow-[0_8px_30px_rgb(0,0,0,0.04)] sm:rounded-2xl my-0 sm:my-8 animate-fade-in-up">
                    <div className="w-24 h-24 rounded-2xl bg-blue-500 flex items-center justify-center shadow-lg mb-8 transform -rotate-3 hover:rotate-0 transition-transform">
                        <i data-feather="users" className="text-white w-10 h-10"></i>
                    </div>
                    <div className="text-center mb-12">
                        <h1 className="text-4xl font-black text-gray-900 tracking-tight">Quiz Setup</h1>
                        <p className="text-gray-500 mt-3 font-medium text-lg">How many players today?</p>
                    </div>
                    
                    <div className="flex items-center space-x-6 bg-gray-50 p-4 rounded-3xl border border-gray-100">
                        <button onClick={() => setCount(Math.max(1, count - 1))} className="w-14 h-14 rounded-2xl bg-white shadow-sm flex items-center justify-center text-2xl text-blue-600 font-bold hover:bg-gray-50 border border-gray-200 transition">-</button>
                        <span className="text-4xl font-black text-gray-800 w-16 text-center">{count}</span>
                        <button onClick={() => setCount(count + 1)} className="w-14 h-14 rounded-2xl bg-white shadow-sm flex items-center justify-center text-2xl text-blue-600 font-bold hover:bg-gray-50 border border-gray-200 transition">+</button>
                    </div>
                    
                    <div className="w-full pt-16">
                        <Button onClick={() => handleSetup(count)}>Start Session</Button>
                    </div>
                </div>
            );
        };

        const AuthScreen = () => {
            const [mode, setMode] = useState('login'); // login or register
            const [username, setUsername] = useState('');
            const [password, setPassword] = useState('');
            const [error, setError] = useState('');
            const [loading, setLoading] = useState(false);

            const handleSubmit = async () => {
                setError('');
                if (!username || !password) {
                    setError('Please fill in all fields.');
                    return;
                }
                setLoading(true);
                
                try {
                    const endpoint = mode === 'login' ? '/api/login' : '/api/register';
                    const res = await fetch(endpoint, {
                        method: 'POST',
                        headers: {'Content-Type': 'application/json'},
                        body: JSON.stringify({ username, password })
                    });
                    
                    const data = await res.json();
                    
                    if (res.ok) {
                        if (mode === 'register') {
                            // After register, auto-login visually by making them login
                            setMode('login');
                            setPassword('');
                            setError('Registered! Please login.');
                        } else {
                            handleAuthSuccess(data); // {name, score}
                        }
                    } else {
                        setError(data || 'An error occurred');
                    }
                } catch (e) {
                    setError('Network error');
                }
                setLoading(false);
            };

            return (
                <div className="flex flex-col p-12 h-full w-full max-w-md mx-auto bg-white border border-gray-100 shadow-[0_8px_30px_rgb(0,0,0,0.04)] sm:rounded-2xl my-0 sm:my-8 animate-fade-in-up justify-center relative">
                    <div className="mb-10 text-center">
                        <h2 className="text-3xl font-black text-gray-900 tracking-tight mb-2">Player {currentUserIndex + 1}</h2>
                        <span className="inline-block bg-blue-50 text-blue-600 font-bold px-4 py-1.5 rounded-full text-xs uppercase tracking-widest">
                            {currentUserIndex + 1} OF {totalUsers}
                        </span>
                        <p className="text-gray-500 text-sm mt-4 font-medium">{mode === 'login' ? 'Login with your credentials' : 'Create an account to play'}</p>
                    </div>

                    <div className="space-y-4 mb-2">
                        <div>
                            <label className="block text-xs font-bold text-gray-400 uppercase tracking-widest mb-2 px-1">Username</label>
                            <Input placeholder="Enter username..." value={username} onChange={e => setUsername(e.target.value)} />
                        </div>
                        <div>
                            <label className="block text-xs font-bold text-gray-400 uppercase tracking-widest mb-2 px-1">Password</label>
                            <Input type="password" placeholder="Enter password..." value={password} onChange={e => setPassword(e.target.value)} />
                        </div>
                    </div>

                    {error && <div className="text-red-600 text-sm text-center font-bold bg-red-50 border border-red-100 py-3 rounded-xl mt-4">{error}</div>}

                    <div className="flex-1"></div>

                    <div className="space-y-6 pt-10">
                        <Button onClick={handleSubmit}>{loading ? 'Processing...' : (mode === 'login' ? 'Continue' : 'Create Account')}</Button>
                        <button 
                            className="w-full text-center text-sm text-gray-500 font-bold hover:text-blue-600 transition"
                            onClick={() => { setMode(mode === 'login' ? 'register' : 'login'); setError(''); setPassword(''); }}
                        >
                            {mode === 'login' ? "New player? Register here" : "Already registered? Log in"}
                        </button>
                    </div>
                </div>
            );
        };

        const Dashboard = () => {
            const user = activeSessions[currentUserIndex];
            const fields = Object.keys(quizData);
            const [globalHighScore, setGlobalHighScore] = useState(0);

            useEffect(() => {
                fetch('/api/stats')
                    .then(res => res.json())
                    .then(data => setGlobalHighScore(data.globalHighScore || 0))
                    .catch(e => console.error(e));
            }, []);
            
            // Reusable card
            const StatCard = ({ icon, title, value }) => (
                <div className="bg-white p-6 rounded-xl border border-gray-100 shadow-sm flex-1 flex flex-col items-start justify-center">
                    <div className="flex items-center space-x-3 mb-2">
                        <div className="w-8 h-8 rounded-full bg-blue-50 flex items-center justify-center text-blue-500">
                            <i data-feather={icon} className="w-4 h-4"></i>
                        </div>
                        <p className="text-sm text-gray-500 font-semibold uppercase tracking-wider">{title}</p>
                    </div>
                    <p className="text-3xl font-black text-gray-900 tracking-tight">{value}</p>
                </div>
            );

            return (
                <div className="flex flex-col h-full w-full max-w-5xl mx-auto bg-white animate-fade-in-up border border-gray-100 shadow-[0_8px_30px_rgb(0,0,0,0.04)] sm:rounded-2xl my-0 sm:my-8 overflow-hidden relative">
                    {/* Header */}
                    <div className="p-12 pb-8 border-b border-gray-100 bg-gray-50/50">
                        <div className="flex justify-between items-center mb-8">
                            <h1 className="text-4xl font-black text-gray-900 tracking-tight">
                                Select <span className="text-blue-600">Category</span>
                            </h1>
                            <div className="flex items-center space-x-3 bg-white px-5 py-2.5 rounded-full shadow-sm border border-gray-100">
                                <div className="w-8 h-8 rounded-full bg-gray-900 flex items-center justify-center text-white font-bold text-xs uppercase shadow-inner">
                                    {user.name.charAt(0)}
                                </div>
                                <span className="text-sm font-bold text-gray-700">{user.name}'s Turn</span>
                            </div>
                        </div>
                        
                        {/* Stats */}
                        <div className="flex flex-col sm:flex-row space-y-4 sm:space-y-0 sm:space-x-6">
                            <StatCard icon="star" title="Current Score" value={user.score} />
                            <StatCard icon="award" title="Highest Record" value={globalHighScore} />
                            <StatCard icon="check-circle" title="Completion" value={Object.keys(completedTopics).length + '/' + getTotalTopics()} />
                        </div>
                    </div>

                    {/* Categories Grid (Web Layout) */}
                    <div className="flex-1 overflow-y-auto p-12 bg-white">
                        <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-6">
                            {fields.map(field => {
                                // check if all topics in field are done
                                const topics = Object.keys(quizData[field]);
                                const isCompleted = topics.every(t => completedTopics[field + ':' + t]);
                                
                                if (isCompleted) return null; // hide finished fields

                                // Find icons based on field names roughly
                                let icon = "book";
                                if (field.includes("Movies")) icon = "film";
                                else if (field.includes("Music")) icon = "music";
                                else if (field.includes("Sports")) icon = "activity";
                                else if (field.includes("Geography")) icon = "globe";
                                else if (field.includes("IT")) icon = "monitor";

                                return (
                                    <div 
                                        key={field}
                                        onClick={() => { setSelectedField(field); setStep('topic'); }}
                                        className="group cursor-pointer bg-white border border-gray-100 p-8 rounded-2xl shadow-sm hover:shadow-lg hover:border-blue-200 transition-all duration-300 transform hover:-translate-y-1"
                                    >
                                        <div className="w-16 h-16 rounded-2xl bg-blue-50 flex items-center justify-center text-blue-500 mb-6 group-hover:scale-110 transition-transform">
                                            <i data-feather={icon} className="w-8 h-8"></i>
                                        </div>
                                        <h3 className="text-xl font-bold text-gray-800 mb-1">{field}</h3>
                                        <p className="text-sm text-gray-500 font-medium">{topics.length} topics available</p>
                                    </div>
                                );
                            })}
                        </div>
                    </div>

                    {/* Footer / Skip Turn */}
                    <div className="p-8 border-t border-gray-100 bg-gray-50 flex justify-end">
                        <Button 
                            variant="outline" 
                            onClick={handleSkipTurn}
                            className="w-auto px-8 border-gray-300 text-gray-600 hover:bg-gray-100 hover:text-gray-900"
                        >
                            End My Turn Early
                        </Button>
                    </div>
                </div>
            );
        };

        const TopicSelection = () => {
            const topics = Object.keys(quizData[selectedField]);
            const remaining = topics.filter(t => !completedTopics[selectedField + ':' + t]);
            
            return (
                <div className="flex flex-col h-full w-full max-w-4xl mx-auto bg-white border border-gray-100 shadow-[0_8px_30px_rgb(0,0,0,0.04)] sm:rounded-2xl my-0 sm:my-8 relative overflow-hidden">
                    <div className="p-12 pb-6 border-b border-gray-100 bg-gray-50/50 flex flex-col sm:flex-row sm:items-center sm:justify-between">
                        <div>
                            <button onClick={() => setStep('dashboard')} className="group flex items-center text-gray-500 hover:text-gray-900 transition font-medium mb-4">
                                <i data-feather="arrow-left" className="w-4 h-4 mr-2 group-hover:-translate-x-1 transition"></i>
                                Back to Categories
                            </button>
                            <h2 className="text-sm font-black text-blue-500 uppercase tracking-widest mb-1">{selectedField}</h2>
                            <h1 className="text-4xl font-black text-gray-900 tracking-tight">Choose Topic</h1>
                        </div>
                    </div>

                    <div className="flex-1 overflow-y-auto p-12">
                        <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-6">
                            {remaining.map(topic => (
                                <div 
                                    key={topic} 
                                    onClick={() => { setSelectedTopic(topic); setStep('quiz'); }}
                                    className="bg-white p-6 rounded-xl border border-gray-100 shadow-sm hover:shadow-md hover:border-blue-200 flex justify-between items-center cursor-pointer transition-all transform hover:-translate-y-1 group"
                                >
                                    <span className="font-bold text-gray-700 text-lg group-hover:text-blue-600 transition">{topic}</span>
                                    <div className="w-10 h-10 rounded-full bg-gray-50 flex items-center justify-center text-xs text-blue-500 group-hover:bg-blue-50 transition">
                                        <i data-feather="play" className="w-5 h-5 ml-0.5"></i>
                                    </div>
                                </div>
                            ))}
                        </div>
                        {remaining.length === 0 && (
                            <div className="text-center py-20 text-gray-400">
                                <i data-feather="check-circle" className="w-16 h-16 mx-auto mb-4 text-green-300"></i>
                                <p className="text-xl font-medium">All topics completed in this category!</p>
                            </div>
                        )}
                    </div>
                </div>
            );
        };

        const QuizRunner = () => {
            const questions = quizData[selectedField][selectedTopic];
            const [qIndex, setQIndex] = useState(0);
            const [selectedAnswer, setSelectedAnswer] = useState(null);
            const [isChecking, setIsChecking] = useState(false);
            const [scoreAccumulator, setScoreAccumulator] = useState(0);

            const currentQ = questions[qIndex];

            const handleSubmit = () => {
                if (selectedAnswer === null) return;
                
                setIsChecking(true);
                const isCorrect = selectedAnswer === currentQ.CorrectAnswer;
                let newScore = scoreAccumulator;
                if (isCorrect) newScore += 10;
                setScoreAccumulator(newScore);

                setTimeout(() => {
                    setIsChecking(false);
                    setSelectedAnswer(null);
                    
                    if (qIndex + 1 < questions.length) {
                        setQIndex(qIndex + 1);
                    } else {
                        // Finished topic
                        handleTopicFinished(newScore);
                    }
                }, 1200);
            };

            const handleEarlyExit = () => {
                // Return to dashboard and save any points acquired so far
                handleTopicFinished(scoreAccumulator);
            };

            return (
                <div className="flex flex-col h-full w-full max-w-4xl mx-auto p-12 bg-white border border-gray-100 shadow-[0_8px_30px_rgb(0,0,0,0.04)] sm:rounded-2xl my-0 sm:my-8 animate-fade-in-up relative overflow-hidden">
                    {/* Header */}
                    <div className="flex justify-between items-center mb-8">
                        <button onClick={() => setStep('topic')} className="w-12 h-12 rounded-full bg-gray-50 flex items-center justify-center text-gray-500 hover:bg-gray-100 hover:text-gray-800 transition" title="Back to Topics">
                            <i data-feather="arrow-left"></i>
                        </button>
                        <span className="font-bold tracking-wide text-gray-400 uppercase text-sm border-2 border-gray-100 px-6 py-2 rounded-full">{selectedTopic}</span>
                        <button onClick={handleEarlyExit} className="w-12 h-12 rounded-full bg-red-50 flex items-center justify-center text-red-500 hover:bg-red-100 transition" title="Save Partial Score & Exit">
                            <i data-feather="x"></i>
                        </button>
                    </div>

                    <div className="max-w-2xl mx-auto w-full">
                        <ProgressBar value={qIndex + 1} max={questions.length} />
                    </div>

                    {/* Question Card */}
                    <div className="bg-gray-50 rounded-2xl p-12 mb-10 text-center flex-1 flex items-center justify-center border border-gray-100 min-h-[200px]">
                        <h2 className="text-3xl font-bold text-gray-800 leading-tight">{currentQ.Text}</h2>
                    </div>

                    {/* Options (Grid for Desktop) */}
                    <div className="grid grid-cols-1 md:grid-cols-2 gap-4 pb-12 w-full max-w-3xl mx-auto">
                        {currentQ.Options.map((opt, i) => {
                            const optionNumber = i + 1;
                            const isSelected = selectedAnswer === optionNumber;
                            const isCorrect = isChecking && optionNumber === currentQ.CorrectAnswer;
                            const isWrong = isChecking && isSelected && optionNumber !== currentQ.CorrectAnswer;

                            let styles = "bg-white p-6 rounded-xl cursor-pointer transition-all border-2 font-medium text-gray-700 flex items-center shadow-sm hover:shadow-md";
                            
                            if (isSelected && !isChecking) styles = "bg-blue-50 border-blue-500 p-6 rounded-xl cursor-pointer transition-all font-semibold text-blue-900 flex items-center shadow-md transform scale-[1.02]";
                            else if (!isSelected && !isChecking) styles += " border-gray-100 hover:border-gray-200";
                            
                            if (isCorrect) styles = "bg-green-50 border-green-500 p-6 rounded-xl font-bold text-green-800 flex items-center";
                            if (isWrong) styles = "bg-red-50 border-red-500 p-6 rounded-xl font-bold text-red-800 flex items-center";
                            // disable unselected ones during check
                            if (isChecking && !isCorrect && !isWrong) styles += " opacity-40 bg-gray-50 border-gray-100";

                            // Remove leading number from option text if exists
                            const optText = opt.replace(/^\d+\.\s*/, '');

                            return (
                                <div key={i} onClick={() => !isChecking && setSelectedAnswer(optionNumber)} className={styles}>
                                    <div className={"w-10 h-10 rounded-full flex items-center justify-center mr-4 text-sm font-black " + (isSelected ? 'bg-blue-500 text-white' : 'bg-gray-100 text-gray-400')}>
                                        {String.fromCharCode(65 + i)}
                                    </div>
                                    <span className="flex-1 text-left text-lg">{optText}</span>
                                    {isCorrect && <i data-feather="check-circle" className="text-green-500 ml-4"></i>}
                                    {isWrong && <i data-feather="x-circle" className="text-red-500 ml-4"></i>}
                                </div>
                            );
                        })}
                    </div>

                    <div className="max-w-md mx-auto w-full">
                        <Button 
                            onClick={handleSubmit} 
                            className={selectedAnswer === null ? 'opacity-50 cursor-not-allowed' : ''}
                        >
                            {isChecking ? 'Checking...' : (qIndex + 1 === questions.length ? 'Finish Topic' : 'Next Question')}
                        </Button>
                    </div>
                </div>
            );
        };

        const ResultsScreen = () => {
            const [finalStats, setFinalStats] = useState(null);

            useEffect(() => {
                fetch('/api/finish', {
                    method: 'POST',
                    headers: {'Content-Type': 'application/json'},
                    body: JSON.stringify({ users: activeSessions })
                }).then(r => r.json()).then(data => {
                    setFinalStats(data.ranking); // Sorted from server
                });
            }, []);

            if (!finalStats) return <div className="flex h-full items-center justify-center"><div className="w-12 h-12 border-4 border-purple-200 border-t-purple-600 rounded-full animate-spin"></div></div>;

            const winner = finalStats[0];

            return (
                <div className="flex flex-col items-center p-12 h-full w-full max-w-4xl mx-auto bg-white border border-gray-100 shadow-[0_8px_30px_rgb(0,0,0,0.04)] sm:rounded-2xl my-0 sm:my-8 relative overflow-hidden">
                    <div className="mt-8 mb-6 relative">
                        <div className="absolute inset-0 bg-yellow-400 blur-2xl opacity-20 rounded-full"></div>
                        <div className="w-32 h-32 rounded-full bg-white flex flex-col items-center justify-center border border-yellow-200 relative z-10 shadow-sm">
                            <i data-feather="award" className="text-yellow-500 w-12 h-12 mb-1"></i>
                            <span className="text-xs font-bold text-gray-400 uppercase tracking-widest">Winner</span>
                        </div>
                    </div>
                    
                    <h1 className="text-4xl font-black text-gray-900 text-center tracking-tight">{winner.name}</h1>
                    <p className="text-blue-500 font-bold text-2xl mt-1">{winner.score} pts</p>

                    <div className="w-full mt-12 space-y-4 flex-1 overflow-y-auto pb-4 max-w-2xl mx-auto">
                        <h3 className="text-xs font-bold text-gray-400 uppercase tracking-widest pl-2 mb-6">Leaderboard</h3>
                        {finalStats.map((u, i) => (
                            <div key={i} className={"bg-white p-5 rounded-xl flex items-center shadow-sm border border-gray-100 transition-all " + (i===0 ? 'border-l-4 border-l-yellow-400 transform scale-105 z-10 relative shadow-md' : 'opacity-90 hover:opacity-100')}>
                                <div className="w-10 font-black text-gray-300 text-xl">{i + 1}</div>
                                <div className="flex-1 font-bold text-gray-800 text-lg">{u.name}</div>
                                <div className="font-bold text-blue-600 bg-blue-50 px-4 py-2 rounded-lg">{u.score}</div>
                            </div>
                        ))}
                    </div>

                    <div className="w-full max-w-md mx-auto py-8">
                        <Button onClick={() => window.location.reload()} variant="outline">Play Again</Button>
                    </div>
                </div>
            );
        };

        // Router replacement
        return (
            <div className="w-full h-full relative">
                {step === 'setup' && <SetupScreen />}
                {step === 'auth' && <AuthScreen />}
                {step === 'dashboard' && <Dashboard />}
                {step === 'topic' && <TopicSelection />}
                {step === 'quiz' && <QuizRunner />}
                {step === 'results' && <ResultsScreen />}
            </div>
        );
    };

    const root = ReactDOM.createRoot(document.getElementById('root'));
    root.render(<App />);
</script>

<style>
    @keyframes fadeInUp {
        from { opacity: 0; transform: translateY(20px); }
        to { opacity: 1; transform: translateY(0); }
    }
    .animate-fade-in-up {
        animation: fadeInUp 0.5s cubic-bezier(0.16, 1, 0.3, 1) forwards;
    }
</style>
</body>
</html>
`

func main() {
	fmt.Println("Fetching new trivia questions from The Trivia API...")
	if err := fetchTriviaQuestions(); err != nil {
		fmt.Printf("Warning: Failed to fetch trivia: %v\n", err)
		if quizData == nil {
			quizData = make(map[string]map[string][]Question)
		}
	} else {
		fmt.Printf("Successfully loaded trivia questions.\n")
	}

	// Serve the React frontend on the root route
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, indexHTML)
	})

	// Register API endpoints
	http.HandleFunc("/api/register", registerHandler)
	http.HandleFunc("/api/login", loginHandler)
	http.HandleFunc("/api/quiz", quizHandler)
	http.HandleFunc("/api/stats", statsHandler)
	http.HandleFunc("/api/finish", finishHandler)

	port := ":8080"
	fmt.Println("🚀 UI Server starting on http://localhost" + port)
	if err := http.ListenAndServe(port, nil); err != nil {
		fmt.Println("Server failed:", err)
	}
}
